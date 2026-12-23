package adapter

import (
	"encoding/binary"
	"errors"
	"testing"
)

func TestAGDecodeInvalidWireRejected(t *testing.T) {
	cases := map[string][]byte{
		"zero field":       {0x00},
		"truncated varint": {0x08, 0x80},
		"truncated fixed8": {0x09, 1, 2, 3},
		"truncated fixed4": {0x0d, 1, 2},
		"oversize bytes":   {0x0a, 0x10, 1, 2},
		"unknown wire 3":   {0x0b},
	}
	for name, blob := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := agDecode(blob); !errors.Is(err, errAGWire) {
				t.Fatalf("expected errAGWire, got %v", err)
			}
		})
	}
}

func TestAGAppendPackedStepsAndTimeBounds(t *testing.T) {
	var packed []byte
	packed = binary.AppendUvarint(packed, 3)
	packed = binary.AppendUvarint(packed, 7)
	got, err := agAppendPackedSteps(nil, packed)
	if err != nil || len(got) != 2 || got[0] != 3 || got[1] != 7 {
		t.Fatalf("packed steps = %v (%v)", got, err)
	}
	if _, err := agAppendPackedSteps(nil, []byte{0x80}); !errors.Is(err, errAGWire) {
		t.Fatalf("expected errAGWire on truncated packed varint, got %v", err)
	}
	if !agTime(agProto{{number: 1, wire: 0, value: 0}}).IsZero() {
		t.Fatal("accepted zero timestamp")
	}
	if !agTime(agProto{{number: 1, wire: 0, value: 100}, {number: 2, wire: 0, value: 1_000_000_000}}).IsZero() {
		t.Fatal("accepted out-of-range nanos")
	}
}

func TestAGMillis(t *testing.T) {
	for _, c := range []struct {
		name string
		data []byte
		want int64
	}{
		{"seconds and nanoseconds", agTestUint(agTestUint(nil, 1, 6), 2, 250_000_000), 6250},
		{"no field", nil, 0},
		{"not a message", []byte{0x80}, 0},
		{"too long to be a reply", agTestUint(nil, 1, 1<<40), 0},
		{"too many nanoseconds", agTestUint(agTestUint(nil, 1, 6), 2, 1<<40), 0},
	} {
		if got := agMillis(agField{data: c.data}); got != c.want {
			t.Errorf("%s: %d ms, want %d", c.name, got, c.want)
		}
	}
}
