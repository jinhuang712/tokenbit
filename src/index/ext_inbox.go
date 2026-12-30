package index

import (
	"context"
	"errors"
	"slices"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// The command never writes to the index. It leaves its work in the inbox, and
// this is how the app takes it.

// maxExtWaiting bounds the files that wait for their adapter to be on again.
const maxExtWaiting = 32

// takeInbox takes what the command left for the app, and gives the adapters to
// scan: an empty name stands for all of them. A file that cannot be used goes,
// and one that the index failed to take stays for the next time. So does usage
// of an adapter that is off, until it is on again or gone.
func (s *Store) takeInbox(ctx context.Context, all adapter.Registry) ([]string, error) {
	files, err := adapter.InboxFiles(s.dir)
	if err != nil {
		return nil, err
	}
	state := adapterStatus(all)
	var scans, waiting []string
	for _, name := range files {
		item, err := adapter.ReadInbox(s.dir, name)
		switch {
		case err != nil: // nobody can use it
		case !item.IsUsage():
			scans = append(scans, item.Adapter)
		case state[item.Adapter] == extDisabled:
			waiting = append(waiting, name)
			continue
		default:
			if err = s.takeUsage(ctx, item, all.Adapters); keepsInbox(err) {
				return scans, err
			}
		}
		if err := adapter.DropInbox(s.dir, name); err != nil {
			return scans, err
		}
	}
	return scans, s.dropWaiting(ctx, waiting[:max(0, len(waiting)-maxExtWaiting)])
}

// dropWaiting gives up the oldest usage where too much of it waits, and says so
// with the sources that it is of.
func (s *Store) dropWaiting(ctx context.Context, files []string) error {
	for _, name := range files {
		if item, err := adapter.ReadInbox(s.dir, name); err == nil {
			if err = s.noteDropped(ctx, item.Adapter, item.Usage); err != nil {
				return err
			}
		}
		if err := adapter.DropInbox(s.dir, name); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) noteDropped(ctx context.Context, id string, list []adapter.SourceUsage) error {
	for _, u := range list {
		o := extOutcome{source: extSource{id, u.Client, u.Profile}, status: extDisabled, beside: true, dropped: max(1, len(u.Result.Events))}
		if err := s.saveOutcome(ctx, o); err != nil {
			return err
		}
	}
	return nil
}

// keepsInbox reports a failure that is not the fault of the file.
func keepsInbox(err error) bool {
	for _, own := range []error{ErrInvalidBatch, adapter.ErrResult, adapter.ErrUnknownAdapter} {
		if errors.Is(err, own) {
			return false
		}
	}
	return err != nil
}

// takeUsage writes what was handed over, but for the clients that their owner
// turned off: those are not read either.
func (s *Store) takeUsage(ctx context.Context, item adapter.InboxItem, list []adapter.RegisteredAdapter) error {
	i := slices.IndexFunc(list, func(reg adapter.RegisteredAdapter) bool { return reg.ID == item.Adapter && reg.Enabled })
	if i < 0 {
		return adapter.ErrUnknownAdapter
	}
	clean := adapter.NewSanitizer(list[i].Manifest)
	usage := make([]adapter.SourceUsage, 0, len(item.Usage))
	for _, u := range item.Usage {
		checked, err := clean.Verify(u)
		if err != nil {
			return err
		}
		usage = append(usage, checked)
	}
	prefs, err := meter.ReadPreferences(s.dir)
	if err != nil {
		return errors.Join(meter.ErrSettings, err)
	}
	var on, off []adapter.SourceUsage
	for _, u := range usage {
		if slices.Contains(prefs.Disabled, u.Client) {
			off = append(off, u)
		} else {
			on = append(on, u)
		}
	}
	if err := s.ingestUsage(ctx, item.Adapter, on); err != nil {
		return err
	}
	return s.noteDropped(ctx, item.Adapter, off)
}
