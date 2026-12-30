// Command tree is an adapter that never answers. It starts a child, which
// stays connected to the address in a file for as long as it lives.
package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"time"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "child" {
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", os.Args[2]) // #nosec G704 -- the test listens there, on this computer
		if err != nil {
			os.Exit(1)
		}
		_, _ = io.Copy(io.Discard, conn)
		return
	}
	var req struct {
		ReadScopes []struct{ Path string } `json:"read_scopes"`
	}
	if json.NewDecoder(os.Stdin).Decode(&req) != nil {
		os.Exit(1)
	}
	root, err := os.OpenRoot(req.ReadScopes[0].Path)
	if err != nil {
		os.Exit(1)
	}
	address, err := root.ReadFile("address")
	if err != nil {
		os.Exit(1)
	}
	child := exec.CommandContext(context.Background(), os.Args[0], "child", string(address)) // #nosec G204 G702 -- it starts itself, to be its own child
	if child.Start() != nil {
		os.Exit(1)
	}
	time.Sleep(time.Minute)
}
