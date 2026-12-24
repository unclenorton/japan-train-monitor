# How the monitor works

[Overview](../README.md) · [Pi setup](raspberry-pi.md) · [Contributing](../CONTRIBUTING.md)

One process runs routing, data refresh, LCD output and the settings server. It shares a board snapshot guarded by a read/write lock. The device clock supplies Japan Standard Time. Rendering runs independently of the network requests.

## From a timetable to two journeys

1. [The importer](../rail/import.go) reads CSV records from the Tokyo Railways GTFS ZIP. It keeps conventional JR East services, excludes paid limited expresses, groups platforms by parent station and records explicit in-seat connections. Station and train metadata stay in memory. Consecutive stops become connections indexed by service and departure in SQLite.
2. [The router](../rail/route.go) searches from the next second after the current time. It applies the service calendar and date exceptions, including departures expressed past 24:00. The service-day boundary is 03:00 JST.
3. A reverse scan works back from the destination. At each connection the rider can stay on board or transfer to a reachable departure. The transfer margin applies only when the rider actually changes trains. The router prefers the earliest arrival and breaks ties with fewer changes.
4. The result is ordered by departure time. The scan rejects routes with more than four changes and detours that a train leaving within 15 minutes would beat by more than 15 minutes. The display keeps the next departure until it leaves and shows RUN after its walking deadline. The second row preserves a walkable alternative or the final service.
5. A separate search from the end of the service day finds the final reachable departure. This keeps the last-train warning visible even when the two-row list changes.

In the demo, both departures from Ueno stop at Kanda. The rider changes to the Chūō Rapid Line there for Shinjuku, so the transfer margin applies. On a through service, the line code can change while the rider stays aboard. The router adds no transfer time in that case.

## Sharing the engine with mobile apps

The importable `github.com/unclenorton/japan-train-monitor/rail` package has no dependency on the display or SQLite. The Pi uses [railsql](../rail/railsql/sqlite.go) to read its existing database. Phones use [a compact store](../rail/compact.go) that indexes the same connections by service. Both implement `rail.Store`, returning connections in descending departure order. Check parity with the optional real-feed tests in [Contributing](../CONTRIBUTING.md).

For a [saved commute](../rail/commute.go), call `Routes` once in each direction. Each segment identifies its line by full route ID and includes intermediate local stops along the selected path. `Schedule` returns journeys for every boarding point in one scan per direction and service day. Apply the walk at read time. Pass fresh cancellations for the affected service date only. The monitor continues to use unrestricted `Journeys` and `LastDeparture`.

## Refresh and failure handling

[Rail feeds](../rail/feeds.go) and [weather](../feeds.go) obtain data independently. [The coordinator](../main.go) publishes new snapshots and recalculates journeys when settings, cancellations, the day or departure deadlines change.

| Input | Normal refresh | When information is missing |
| --- | --- | --- |
| [Tokyo rail schedule](https://mkuran.pl/gtfs/) | Startup and daily, with an ETag when available | Keep the last validated database and retry a failed refresh in five minutes. |
| Trip updates | 30 seconds | Discard reports older than 90 seconds. Use scheduled departures. |
| Service alerts | 30 seconds | Discard the alert snapshot after 10 minutes. |
| [Weather](https://open-meteo.com/) | 15 minutes, one minute after failure | Drop the forecast after 90 minutes and use a local day/night fallback. |

A timetable refresh streams into a temporary database, checks it and renames it over the previous file. Settings are also saved by replacing a temporary file. Keep the data directory writable and outside version control.

Explicit trip cancellations can change routing. Other delays and alerts provide context only. A train can recover time, so a delay never extends a leave-by deadline. The line status shows the largest observed delay across a line, which may concern a different train or direction.

## Rendering

[The scene](../art.go) uses a 240 × 50 pixel canvas enlarged by two. [The rest of the board](../display.go) is drawn at 480 × 320. Japanese characters use cached, pixel-aligned 16 × 16 masks. Keep thin strokes on the grid when changing the font or scale.

[The Linux backend](../frame_linux.go) reads framebuffer geometry and channel offsets, then maps the display into memory. [The writer](../frame.go) converts pixels to native color and updates the changed span of each row. It compares against mapped memory so the next frame repairs external changes, including console cursor artifacts. The refresh loop runs four times per second.

## Local HTTP interface

The [settings page](../assets/settings.html) and [handlers](../web.go) ship in the binary. The following endpoints serve that page and may change along with it.

| Request | Result |
| --- | --- |
| `GET /` | Settings, journeys and preview |
| `GET /preview.png` | Native 480 × 320 image before device brightness adjustment |
| `GET /api/settings` | Configuration, station and line catalogs, readiness and demo flags |
| `GET /api/status` | Feed health, scheduled journeys, monitored lines, notices and last-train message |
| `POST /api/settings` | A complete JSON configuration using the IDs from the station and line catalogs. Returns 204 on success. |

The demo is read-only. Use the web form to make changes. See [network access](raspberry-pi.md#network-access) before exposing the server to other devices.
