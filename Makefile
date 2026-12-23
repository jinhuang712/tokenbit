# The packages, with the build tool of MyGo that go.mod pins, and the pictures
# of the README and of the site.
OUT ?= dist
export CGO_ENABLED = 0
export GOFLAGS = -tags=mygo_nowebview

.PHONY: test macos windows pictures films sample notices
test:
	go test ./...

macos: # Tokenbit.app and its disk image, for Apple silicon and Intel
	go tool mygo build -platform darwin/universal -o $(OUT)

windows: # Tokenbit.exe, and its installer where NSIS is installed
	GOOS=windows GOARCH=amd64 GOFLAGS= go build -trimpath -ldflags="-s -w" -o resources/windows-amd64/tokenbit.com ./tools/console
	go tool mygo build -platform windows/amd64 -o $(OUT)

# The website is on the branch `site`, which has its own copy of these pictures.
pictures: # every page with the sample data, for the README and the site
	mkdir -p docs/pictures
	TOKENBIT_PICTURES="$(CURDIR)/docs/pictures" go test -count=1 -run TestPictures .

films: # the moving pictures of the README, with ffmpeg
	tools/films.sh docs/pictures

sample: # a home folder with the logs of a developer who does not exist
	go run ./tools/sample $(OUT)/sample

notices: # the licences of what the packages contain
	go run ./tools/notices
