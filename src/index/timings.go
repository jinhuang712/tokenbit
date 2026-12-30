package index

import "github.com/jinhuang712/tokenbit/src/meter"

// Use a session-scoped turn key. A turn can contain multiple requests and
// messages, and the two sides can arrive in separate index transactions.
func turnKey(session, turn string) string {
	return meter.Hash(session + "|" + turn)
}

func (w *writer) recordTimes(ch change) error {
	if err := w.recordRequestTimes(ch); err != nil {
		return err
	}
	return w.recordMessageTimes(ch)
}

func requestTimingTurn(e meter.Event) (string, bool) {
	switch {
	case e.Client == "codex" && e.Turn != "":
		return turnKey(e.Session, e.Turn), true
	case (e.Client == "opencode" || meter.ValidExtClient(e.Client)) && e.ElapsedMS > 0:
		return "", true
	default:
		return "", false
	}
}

func (w *writer) prepareRequestTime() error {
	if w.insertReqTime != nil {
		return nil
	}
	stmt, err := w.tx.PrepareContext(w.ctx, `INSERT INTO request_times VALUES(?,?,?,?,?)
            ON CONFLICT(file,id) DO UPDATE SET turn='' WHERE turn<>excluded.turn`)
	if err != nil {
		return err
	}
	w.insertReqTime = stmt
	return nil
}

func (w *writer) recordRequestTimes(ch change) error {
	for _, e := range ch.events {
		turn, ok := requestTimingTurn(e)
		if !ok {
			continue
		}
		if err := w.prepareRequestTime(); err != nil {
			return err
		}
		if _, err := w.insertReqTime.ExecContext(w.ctx, ch.key, e.ID, turn, e.ElapsedMS, e.ToFirstMS); err != nil {
			return err
		}
	}
	return nil
}

func (w *writer) recordMessageTimes(ch change) error {
	if len(ch.messages) == 0 {
		return nil
	}
	if w.insertMsgTime == nil {
		stmt, err := w.tx.PrepareContext(w.ctx, `INSERT INTO message_times VALUES(?,?,?,?,?,?,?,?,0)
       ON CONFLICT(file,item) DO UPDATE SET conflict=1
       WHERE (turn,model,stamp,phase,tokens,elapsed)<>(excluded.turn,excluded.model,excluded.stamp,excluded.phase,excluded.tokens,excluded.elapsed)`)
		if err != nil {
			return err
		}
		w.insertMsgTime = stmt
	}
	for _, m := range ch.messages {
		// Replays are idempotent. Don't pick an arbitrary clock if a stable
		// item ID reappears with contradictory measurements in the same file.
		if _, err := w.insertMsgTime.ExecContext(w.ctx, ch.key, m.ID, turnKey(ch.state.Cursor.Session, m.Turn), m.Model, m.At.UnixMilli(), m.Phase, m.Tokens, m.DurationMS); err != nil {
			return err
		}
	}
	return nil
}

// storeOutputTime keeps how long a reply was being written beside its charge.
// Rows of one reply that were read apart can turn out to lie days apart, too.
func (w *writer) storeOutputTime(file string, e meter.Event) error {
	if e.OutputMS <= 0 || e.OutputMS > maxEventMillis {
		return nil
	}
	if w.insertOutput == nil {
		stmt, err := w.tx.PrepareContext(w.ctx, "INSERT OR REPLACE INTO output_times VALUES(?,?,?)")
		if err != nil {
			return err
		}
		w.insertOutput = stmt
	}
	_, err := w.insertOutput.ExecContext(w.ctx, file, e.ID, e.OutputMS)
	return err
}
