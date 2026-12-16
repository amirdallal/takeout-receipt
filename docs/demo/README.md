# The demo recording

`docs/demo.gif` is made from synthetic data only: `makedemo` draws the photos in code and writes
a two-part Takeout export plus a "copied" folder with one photo left out and one renamed and
re-dated. The recording shows the real output of `takeout-receipt check` on that data and the
report it wrote.

To make it again, with Docker, from the repository root:

```sh
docker build -f docs/demo/Dockerfile --output docs .
```

That builds the command, runs `makedemo`, records `demo.tape` with
[VHS](https://github.com/charmbracelet/vhs) v0.10.0, takes a screenshot of the report with
Chromium and joins both into `docs/demo.gif` with ffmpeg (`record.sh`).

To look at the data yourself instead:

```sh
go run ./docs/demo/makedemo -out demo
cd demo && go run ../cmd/takeout-receipt check --takeout takeout/takeout-20261216T090000Z-1-001.zip --target "My Photos" --expect 21
```
