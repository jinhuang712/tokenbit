package adapter

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

const (
	agWireVarint  = 0
	agWireFixed64 = 1
	agWireBytes   = 2
	agWireFixed32 = 5

	agTagShift       = 3
	agWireMask       = 7
	agMaxFieldNumber = 1 << 29
	agFixed64Size    = 8
	agFixed32Size    = 4
	agMaxIDLen       = 1024
	agMaxUnixSeconds = 253402300799
	agMaxUnixNanos   = 999999999

	agMaxOutputSeconds = 24 * 60 * 60

	agFieldModelID    = 1
	agFieldInput      = 2
	agFieldOutput     = 3
	agFieldWritten    = 4
	agFieldRead       = 5
	agFieldProviderID = 6
	agFieldInternalID = 7
	agFieldReasoning  = 9
	agFieldVisible    = 10
	agFieldRespID     = 11
	agFieldMsgID      = 12

	agGenPayloadField    = 1
	agGenStepsField      = 2
	agGenModelIDField    = 3
	agGenUsageField      = 4
	agGenTimestampField  = 9
	agGenTimestampNested = 4
	agGenOutputField     = 12 // how long the reply was being written, inferred from the data
	agGenRetryField      = 17
	agGenModelLabelA     = 19
	agGenModelLabelB     = 21

	agStepAltTimeField  = 1
	agStepTimeField     = 8
	agStepUsageField    = 9
	agStepModelField    = 24
	agStepModelProvider = 7
	agStepModelLabelA   = 12
	agStepModelLabelB   = 8
	agStepRetryField    = 28
	agRetryUsageField   = 2
	agTimeSecondsField  = 1
	agTimeNanosField    = 2
)

type agField struct {
	number uint64
	wire   uint64
	value  uint64
	data   []byte
}

type agProto []agField

var errAGWire = errors.New("invalid Antigravity metadata")

// The conversation database uses protobuf metadata for both generation and
// step records. Only these metadata messages and their usage fields are read.
func agDecode(data []byte) (agProto, error) {
	var fields agProto
	for len(data) != 0 {
		field, rest, err := agDecodeField(data)
		if err != nil {
			return nil, err
		}
		fields = append(fields, field)
		data = rest
	}
	return fields, nil
}

func agDecodeField(data []byte) (agField, []byte, error) {
	tag, n := binary.Uvarint(data)
	fieldNum := tag >> agTagShift
	if n <= 0 || fieldNum == 0 || fieldNum >= agMaxFieldNumber {
		return agField{}, nil, errAGWire
	}
	data = data[n:]
	field := agField{number: fieldNum, wire: tag & agWireMask}
	var size int
	switch field.wire {
	case agWireVarint:
		field.value, n = binary.Uvarint(data)
		if n <= 0 {
			return agField{}, nil, errAGWire
		}
		size = n
	case agWireFixed64:
		size = agFixed64Size
	case agWireBytes:
		length, read := binary.Uvarint(data)
		if read <= 0 || length > math.MaxInt || int(length) > len(data)-read {
			return agField{}, nil, errAGWire
		}
		data = data[read:]
		size = int(length)
		field.data = data[:size]
	case agWireFixed32:
		size = agFixed32Size
	default:
		return agField{}, nil, errAGWire
	}
	if size > len(data) {
		return agField{}, nil, errAGWire
	}
	return field, data[size:], nil
}

func (p agProto) field(number uint64) agField {
	for _, f := range slices.Backward(p) {
		if f.number == number {
			return f
		}
	}
	return agField{}
}

func (p agProto) message(number uint64) (agProto, error) {
	return agDecode(p.field(number).data)
}

type agAttempt struct {
	tokens              codex.Tokens
	noCache, hasUsage   bool
	modelID, providerID uint64
	keys                [3]string // response, provider-assigned message, internal message
}

func agUsage(p agProto) (agAttempt, error) {
	a := agAttempt{modelID: p.field(agFieldModelID).value, providerID: p.field(agFieldProviderID).value}
	for i, number := range [3]uint64{agFieldRespID, agFieldMsgID, agFieldInternalID} {
		if id := p.field(number).data; len(id) > 0 && len(id) <= agMaxIDLen {
			a.keys[i] = "antigravity:" + strconv.Itoa(i) + ":" + meter.Hash(string(id))
		}
	}
	count, hasUsage, err := agUsageCounts(p)
	if err != nil || !hasUsage {
		return a, err
	}
	a.hasUsage = true
	input, reportedOutput, written, read, reasoning, visible := count[0], count[1], count[2], count[3], count[4], count[5]
	// Field 3 is total output. Field 10, when present, supplies visible
	// output and repairs the total when its value would exclude reasoning.
	visible = max(visible, reportedOutput-reasoning)
	var valid bool
	a.tokens, valid = dbTokens(input, read, written, visible, reasoning)
	if !valid {
		return a, errAGWire
	}
	a.noCache = p.field(agFieldWritten).number == 0 && p.field(agFieldRead).number == 0
	return a, nil
}

func agUsageCounts(p agProto) ([6]int64, bool, error) {
	var count [6]int64
	hasUsage := false
	for i, number := range [6]uint64{agFieldInput, agFieldOutput, agFieldWritten, agFieldRead, agFieldReasoning, agFieldVisible} {
		field := p.field(number)
		if field.wire != agWireVarint || field.value > math.MaxInt64 {
			return count, false, errAGWire
		}
		count[i] = int64(field.value)
		hasUsage = hasUsage || field.number != 0
	}
	return count, hasUsage, nil
}

type agRow struct {
	index               int64
	at                  time.Time
	model               string
	modelID, providerID uint64
	steps               []int64
	primary             agAttempt
	retries             []agAttempt
	generation          bool
	outputMS            int64
}

func agTime(p agProto) time.Time {
	seconds, nanos := p.field(agTimeSecondsField).value, p.field(agTimeNanosField).value
	if seconds == 0 || seconds > agMaxUnixSeconds || nanos > agMaxUnixNanos {
		return time.Time{}
	}
	return time.Unix(int64(seconds), int64(nanos)).UTC()
}

// agMillis reads a duration of seconds and nanoseconds. A field of another
// shape is no duration, and says nothing about the rest of the record.
func agMillis(f agField) int64 {
	p, err := agDecode(f.data)
	if err != nil {
		return 0
	}
	seconds, nanos := p.field(agTimeSecondsField).value, p.field(agTimeNanosField).value
	if seconds > agMaxOutputSeconds || nanos > agMaxUnixNanos {
		return 0
	}
	return int64(seconds)*1000 + int64(nanos)/int64(time.Millisecond)
}

func agLabel(p agProto, fields ...uint64) string {
	for _, number := range fields {
		if label := meter.Label(strings.ToLower(strings.TrimSpace(string(p.field(number).data)))); label != "" {
			return label
		}
	}
	return ""
}

func agReadGenerationRow(index int64, blob []byte) (agRow, error) {
	root, err := agDecode(blob)
	if err != nil {
		return agRow{}, err
	}
	p, err := root.message(agGenPayloadField)
	if err != nil {
		return agRow{}, err
	}
	steps, err := agDecodeSteps(root)
	if err != nil {
		return agRow{}, err
	}
	atMsg, err := p.message(agGenTimestampField)
	if err != nil {
		return agRow{}, err
	}
	atMsg, err = atMsg.message(agGenTimestampNested)
	if err != nil {
		return agRow{}, err
	}
	row := agRow{
		index: index, generation: true, steps: steps,
		modelID: p.field(agGenModelIDField).value, model: agLabel(p, agGenModelLabelA, agGenModelLabelB), at: agTime(atMsg),
		outputMS: agMillis(p.field(agGenOutputField)),
	}
	return agPopulateAttempts(row, p, agGenUsageField, agGenRetryField)
}

func agReadStepRow(index int64, blob []byte) (agRow, error) {
	p, err := agDecode(blob)
	if err != nil {
		return agRow{}, err
	}
	model, err := p.message(agStepModelField)
	if err != nil {
		return agRow{}, err
	}
	atField := uint64(agStepTimeField)
	if p.field(atField).data == nil {
		atField = agStepAltTimeField
	}
	atMsg, err := p.message(atField)
	if err != nil {
		return agRow{}, err
	}
	row := agRow{
		index: index, modelID: model.field(agFieldModelID).value, providerID: model.field(agStepModelProvider).value,
		model: agLabel(model, agStepModelLabelA, agStepModelLabelB), at: agTime(atMsg),
	}
	return agPopulateAttempts(row, p, agStepUsageField, agStepRetryField)
}

func agDecodeSteps(root agProto) ([]int64, error) {
	var steps []int64
	for _, f := range root {
		if f.number != agGenStepsField {
			continue
		}
		if f.wire == agWireVarint && f.value <= math.MaxInt64 {
			steps = append(steps, int64(f.value))
		}
		var err error
		steps, err = agAppendPackedSteps(steps, f.data)
		if err != nil {
			return nil, err
		}
	}
	return steps, nil
}

func agAppendPackedSteps(steps []int64, remaining []byte) ([]int64, error) {
	for len(remaining) > 0 {
		value, n := binary.Uvarint(remaining)
		if n <= 0 || value > math.MaxInt64 {
			return nil, errAGWire
		}
		steps = append(steps, int64(value))
		remaining = remaining[n:]
	}
	return steps, nil
}

func agPopulateAttempts(row agRow, p agProto, usageField, retryField uint64) (agRow, error) {
	usage, err := p.message(usageField)
	if err != nil {
		return row, err
	}
	row.primary, err = agUsage(usage)
	if err != nil {
		return row, err
	}
	row.retries, err = agReadRetries(p, retryField)
	return row, err
}

func agReadRetries(p agProto, retryField uint64) ([]agAttempt, error) {
	var retries []agAttempt
	for _, field := range p {
		if field.number != retryField {
			continue
		}
		retry, err := agDecode(field.data)
		if err != nil {
			return nil, err
		}
		usage, err := retry.message(agRetryUsageField)
		if err != nil {
			return nil, err
		}
		attempt, err := agUsage(usage)
		if err != nil {
			return nil, err
		}
		if attempt.hasUsage {
			retries = append(retries, attempt)
		}
	}
	return retries, nil
}
