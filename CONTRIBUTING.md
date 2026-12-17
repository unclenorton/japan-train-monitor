# Contributing to Japan Train Monitor

You can work on routing, graphics and the settings page without owning a Pi or sharing your commute. [How the monitor works](docs/architecture.md) maps each feature to its Go source.

## Run a local copy

Start from a clone of your fork or a branch in this repository. Install Go 1.27 or newer and Make. Packaging also requires a POSIX shell and tar.

```sh
git switch -c improve-station-search
make build
bin/train-monitor -demo
```

Open [the local preview](http://127.0.0.1:8080). The demo uses synthetic data and does not save settings. Stop it with Ctrl+C. To try the live editor without touching your usual configuration, run `bin/train-monitor -data data/dev`. Rebuild and restart after changing Go, HTML or embedded assets.

## Reproduce a problem

**Routing.** Include the station pair, date and time in JST, walk and transfer margins, service direction, expected departure and actual result. Use another station pair that demonstrates the issue if the original would disclose your routine. A timetable can change, so include its download date. A small synthetic example is ideal for a regression test.

**Display.** Include the viewport size or panel resolution, color depth, browser or driver and a cropped image if helpful. Say whether the issue also appears at `/preview.png`. For framebuffer problems, include the Pi model and OS architecture. Remove passwords, private hostnames, home addresses and unrelated logs from reports.

Use a private channel to notify a maintainer of a security issue before disclosing details publicly.

## Choose the right checks

Run the basic checks from the repository root. They use local fixtures after dependencies have been downloaded.

```sh
gofmt -w *.go rail/*.go rail/railsql/*.go
make test
```

- **Routing or imports** — add a deterministic case in [the rail tests](rail/behavior_test.go) or [commute tests](rail/commute_test.go). Cover exact walking and transfer cutoffs, midnight or cancellations where relevant. Try the optional timetable check below.
- **Rendering** — inspect all five [reference images](docs/). For intentional changes, regenerate them, review the image diff and run the tests again. Check kanji strokes, long station names and last-train notices. Avoid relying on color alone.
- **Web UI** — try a phone, a tablet and a desktop. At 390, 807, 920, 921 and 1280 pixels, verify that the preview fits and the page has no horizontal scroll. Check saving, reloading and swapping stations in live mode.
- **Deployment** — run `make package` and inspect `tar -tzf bin/train-monitor-pi.tar.gz`. For hardware changes, follow [Pi setup](docs/raspberry-pi.md). Include which hardware you actually tested.

### Test a real timetable

Download the [rail schedule](https://mkuran.pl/gtfs/) into the ignored data directory. The integration test imports into a temporary database. Regular tests skip it when `TOKYO_ZIP` is unset.

```sh
mkdir -p data
curl -fL https://mkuran.pl/gtfs/tokyo/rail.zip -o data/rail.zip
TOKYO_ZIP="$PWD/data/rail.zip" go test -count=1 -run '^Test(Tokyo|CommuteFeed)$' -v ./...
```

For a schedule-only snapshot, use a date covered by the current feed. This example uses the current JST date and a fixed morning time.

```sh
day=$(TZ=Asia/Tokyo date +%F)
bin/train-monitor -data data/repro -import data/rail.zip -offline \
  -at "${day}T08:26:12" -snapshot data/morning.png
```

### Update visual fixtures

Generate the five documentation screenshots from the simulated Ueno → Shinjuku trip. The test uses the demo directly and never loads saved settings. Keep personal snapshots under `data/` and check the station names before sharing images.

```sh
UPDATE_GOLDEN=1 go test -count=1 -run '^TestPreviews$'
go test -run '^$' -bench BenchmarkRender -benchmem
make test
```

On a small Pi, check memory after the first import and again after a day of use. Verify the clock advances during a network outage, live data expires and refresh resumes without restarting. The target is under 100 MiB steady-state resident memory. The service’s 72 MiB Go memory setting is a soft limit.

## Send a pull request

Keep the change focused. Explain the problem, what changed and how you verified it. Include before and after previews for visual changes and note any hardware checks you could not run. Documentation fixes can be tested by following the changed steps and checking links.

Please keep downloaded feeds, local settings, credentials, binaries and private logs out of Git. Use original or appropriately licensed assets and include attribution and license files for new dependencies. Contributions to the project are under the [MIT License](LICENSE).
