// Command sample fills a folder with the logs of a developer who does not
// exist. Start Tokenbit with HOME set to that folder and TOKENBIT_DATA_DIR
// set to the folder tokenbit in it to look at the app without your own usage.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jinhuang712/tokenbit/internal/sample"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/sample FOLDER")
		os.Exit(2)
	}
	if err := sample.Write(context.Background(), os.Args[1], time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "sample:", err)
		os.Exit(1)
	}
}
