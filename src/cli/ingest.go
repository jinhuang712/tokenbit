package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// The ingest command takes usage that nobody has to fetch.

const ingestCommand = "ingest"

func runIngest(ctx context.Context, args []string, in io.Reader, out *json.Encoder, stderr io.Writer) int {
	doc, err := ingestResult(ctx, args, in)
	if errors.Is(err, flag.ErrHelp) {
		return runSubcommandHelp(out, stderr, []string{ingestCommand})
	}
	if err != nil {
		return handleAdapterError(out, stderr, err)
	}
	return encodeJSONOutput(out, doc)
}

func ingestResult(ctx context.Context, args []string, in io.Reader) (map[string]any, error) {
	var id string
	err := parseSettingFlags(ingestCommand, args, func(fs *flag.FlagSet) error {
		fs.StringVar(&id, "adapter", "", "")
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !meter.ValidExtSegment(id) {
		return nil, cliArgError{command: ingestCommand, reason: "--adapter is the ID of an adapter that is enabled"}
	}
	return withDataDir(func(dataDir string) (map[string]any, error) {
		reg, err := enabledAdapter(dataDir, id)
		if err != nil {
			return nil, err
		}
		data, err := readUntil(ctx, io.LimitReader(in, adapter.MaxIngestInput+1))
		if err != nil {
			return nil, err
		}
		usage, err := adapter.DecodeIngest(reg, data)
		if err != nil {
			return nil, err
		}
		doc := map[string]any{"schema_version": schemaVersion, "adapter": id, "status": "queued"}
		countIngest(doc, usage)
		if len(usage) == 0 {
			doc["status"] = "empty"
			return doc, nil
		}
		return doc, adapter.QueueUsage(dataDir, id, usage)
	})
}

// readUntil reads everything, or gives up when ctx ends. Nobody can interrupt a
// read of a terminal or a pipe, so that one goes on until the command is over.
func readUntil(ctx context.Context, in io.Reader) ([]byte, error) {
	type read struct {
		data []byte
		err  error
	}
	done := make(chan read, 1)
	go func() {
		data, err := io.ReadAll(in)
		done <- read{data, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case got := <-done:
		if got.err != nil {
			return nil, adapter.ErrProtocol
		}
		return got.data, nil
	}
}

func countIngest(doc map[string]any, usage []adapter.SourceUsage) {
	var events, observations, rejections int
	for _, u := range usage {
		events += len(u.Result.Events)
		observations += len(u.Result.Observations)
		rejections += len(u.Result.Rejections)
	}
	doc["sources"], doc["events"], doc["observations"], doc["rejections"] = len(usage), events, observations, rejections
}
