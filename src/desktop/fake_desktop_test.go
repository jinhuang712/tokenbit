package desktop

import (
	"os"
	"testing"

	"github.com/egoist/mygo/apptest"
)

// The tests run inside the app on a fake desktop, so that they can open and
// close its windows without one on the screen.
func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }
