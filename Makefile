# The packages, with the build tool of MyGo that go.mod pins, and the pictures
# of the README and of the site.
OUT ?= dist
export CGO_ENABLED = 0
export GOFLAGS = -tags=mygo_nowebview

.PHONY: test macos windows pictures sample notices
test:
	go test ./...

macos: # Tokenbit.app and its disk image, for Apple silicon and Intel; with APPLE_TEAM, notarized by Apple
	go tool mygo build -platform darwin/universal -o $(OUT)

windows: # Tokenbit.exe, and its installer where NSIS is installed
	GOOS=windows GOARCH=amd64 GOFLAGS= go build -trimpath -ldflags="-s -w" -o resources/windows-amd64/tokenbit.com ./src/console
	go tool mygo build -platform windows/amd64 -o $(OUT)

# The website is on the branch `site`, and takes its pictures from here.
pictures: # every page with the sample data, still and moving, with ffmpeg; the README shows a few
	mkdir -p "$(OUT)/pictures" docs/pictures
	TOKENBIT_PICTURES="$(abspath $(OUT))/pictures" go test -count=1 -run TestPictures ./src/pages
	tools/films.sh "$(OUT)/pictures"
	cd "$(OUT)/pictures" && cp tour-*.gif overview-*.png menu-bar-* "$(CURDIR)/docs/pictures"

sample: # a home folder with the logs of a developer who does not exist
	go run ./tools/sample $(OUT)/sample

notices: # the licences of what the packages contain
	go run ./tools/notices
