# AGENTS.md

## Local macOS Reinstall

After landing code changes that affect the desktop app or CLI on macOS, always rebuild and reinstall `/Applications/Tokenbit.app` so the local app immediately runs the updated build:

1. Build the local native app bundle (without `.dmg` packaging or Apple notarization):

   ```sh
   CGO_ENABLED=0 GOFLAGS=-tags=mygo_nowebview go tool mygo build -skip-dmg -o dist
   ```

2. Stop any running `Tokenbit` process cleanly (so the local SQLite index closes properly), atomically replace `/Applications/Tokenbit.app`, and relaunch it:

   ```sh
   app="dist/darwin-$(go env GOARCH)/Tokenbit.app"
   was_running=0
   if pgrep -xq Tokenbit; then
     was_running=1
     pkill -TERM -x Tokenbit
     for _ in $(seq 20); do pgrep -xq Tokenbit || break; sleep 0.25; done
   fi
   rm -rf /Applications/.Tokenbit.app.new /Applications/.Tokenbit.app.old
   ditto "$app" /Applications/.Tokenbit.app.new
   if [[ -e /Applications/Tokenbit.app ]]; then mv /Applications/Tokenbit.app /Applications/.Tokenbit.app.old; fi
   mv /Applications/.Tokenbit.app.new /Applications/Tokenbit.app
   rm -rf /Applications/.Tokenbit.app.old
   if [[ $was_running -eq 1 ]]; then open -a /Applications/Tokenbit.app; fi
   ```

3. Verify the installed bundle timestamp / running process matches the freshly built app.
