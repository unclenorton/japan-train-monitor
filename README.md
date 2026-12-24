# Japan Train Monitor

A 480 × 320 departure board for Raspberry Pi that tells you **when to leave home**. It lists upcoming departures, shows where to change and checks for disruptions along the way. The pixel-art skyline follows the local weather, season and time of day.

![Spring morning with two departures from Ueno to Shinjuku via Kanda](docs/spring.png)

[Pi setup](docs/raspberry-pi.md) · [How it works](docs/architecture.md) · [Contributing](CONTRIBUTING.md)

## Try it on your computer

You need [Go 1.27](https://go.dev/dl/) or newer and Make. Run these commands from a terminal. The first build downloads Go modules.

```sh
git clone https://github.com/unclenorton/japan-train-monitor.git
cd japan-train-monitor
make build
bin/train-monitor -demo
```

Open [localhost:8080](http://127.0.0.1:8080). The read-only demo uses simulated departures, delays and weather, just like the screenshots. You can try it without a Pi, an API key or a timetable.

Press Ctrl+C to stop the demo, then run `bin/train-monitor` for live operation. Allow time for the first timetable import. The app saves its database and settings under `data/`. Once the timetable is cached, `bin/train-monitor -offline` works without internet access.

**On a Raspberry Pi**, run `make package` on your development machine and follow the [installation guide](docs/raspberry-pi.md). The bundle includes both 32-bit and 64-bit Linux executables. A desktop environment is optional.

## Set your commute

1. Search **From** and **To** by Japanese or romanized name. A fresh install starts with 上野 (Ueno) → 新宿 (Shinjuku).
2. Enter your full door-to-platform time under **Walk**. Set **Transfer** to the minimum time you need between trains. Both default to five minutes.
3. Choose extra lines to watch, adjust brightness or disable animation, then select **Save changes**. Tap the preview to open a full-size snapshot in a new tab.

Coverage is limited to conventional JR East services in the Tokyo-area feed. The app excludes paid limited expresses. Some station pairs have no connection within this network. A through train can serve your transfer station even if its displayed destination is elsewhere.

## Read the board

At **08:26:12**, a train departing at **08:32** gives you **48 seconds** to leave for a five-minute walk. A reported delay never moves the leave-by deadline later.

| Display | Meaning |
| --- | --- |
| LEAVE | Time to walk out the door and countdown to that time |
| DEPART / +1 | Scheduled departure at your origin, with +1 for tomorrow |
| VIA / ARR | Where to change, which line to board and scheduled arrival at your destination |
| +5m | A reported delay on that train, or the largest observed delay on a line in the status strip |
| OK / -- | No delay in available reports, or insufficient current data |
| ALERT / CXL | Service notice or reported cancellation. Open the settings page for details. |
| Forecast | Temperature and precipitation probability near the origin for the next hour and four and eight hours from the current hour |

**LAST TRAIN AT** appears 30 minutes before the last scheduled connection to your destination, even if earlier trains occupy both rows. After the walk time runs out, [**RUN**](docs/run.png) replaces the countdown until scheduled departure. The second row shows the next train you can reach at walking pace, or the last train if its walking window has also passed.

![Winter night with a highlighted last connection and a line alert](docs/last-train.png)

All times use Japan Standard Time. The router removes known cancellations but uses scheduled times for transfers. Delayed trains can miss connections. Check operator information during disruptions.

## Data, privacy and licensing

Routing runs on the device. The app downloads regional rail feeds and sends the origin station’s coordinates to the weather service. The desktop preview listens only on localhost. The Pi installer exposes settings on the local network by default. See [network access](docs/raspberry-pi.md#network-access) before installing.

The code and original artwork are available under the [MIT License](LICENSE). Third-party materials have separate terms.

- [Tokyo Railways](https://mkuran.pl/gtfs/) by Mikołaj Kuranowski supplies the timetable, trip updates and alerts. Schedules © 2019–2025 Akihiko Kusanagi, via [Mini Tokyo 3D](https://github.com/nagix/mini-tokyo-3d) under MIT. Live reports are filtered and summarized under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
- Forecasts come from [Open-Meteo](https://open-meteo.com/). Its [free API terms](https://open-meteo.com/en/terms) cover noncommercial use.
- [DotGothic16](assets/OFL.txt) is bundled under the SIL Open Font License. The Pi archive includes Go dependency notices in `bin/DEPENDENCIES.txt`.

Found an incorrect connection or want to add a scene? The [contributing guide](CONTRIBUTING.md) explains how to reproduce a journey, test changes and submit a pull request.
