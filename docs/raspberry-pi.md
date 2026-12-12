# Raspberry Pi setup

[Overview](../README.md) · [How it works](architecture.md) · [Contributing](../CONTRIBUTING.md)

The monitor runs as a single Go executable on Raspberry Pi OS. Build on a laptop, then copy the bundle to the Pi. You can run the browser interface alone while you configure the panel.

## 1. Check the display

The LCD needs a Linux framebuffer driver configured for **480 × 320 landscape** with 16-bit or 32-bit true color. The tested setup is a 512 MB Raspberry Pi Model B+ with 32-bit Raspberry Pi OS, an ILI9486 SPI panel at 16 MHz and the `fb_ili9486` driver.

Run on the Pi to identify the framebuffer and OS architecture.

```sh
dpkg --print-architecture
for f in /sys/class/graphics/fb[0-9]*; do
  [ -d "$f" ] || continue
  echo "$f"
  cat "$f/name" "$f/virtual_size" "$f/bits_per_pixel"
done
```

For example, `fb1`, `480,320` and `16` indicate a candidate at `/dev/fb1`. Choose the device belonging to the LCD. The monitor draws over anything else using it. If only a raw SPI device appears, follow the panel manufacturer’s instructions for installing its framebuffer driver and setting rotation and SPI speed. The app does not configure GPIO or boot overlays.

## 2. Build and transfer

On your computer, with Go 1.27 or later, Make and tar installed, run from the project root. Replace the SSH destination with your Pi’s login and hostname.

```sh
make package
scp bin/train-monitor-pi.tar.gz user@raspberrypi.local:
```

On the Pi, extract the bundle into a new directory.

```sh
mkdir -p ~/train-monitor
tar -xzf ~/train-monitor-pi.tar.gz -C ~/train-monitor
cd ~/train-monitor
```

## 3. Choose one installation method

### System service

Run the installer once, substituting your framebuffer device.

```sh
sudo sh deploy/install.sh /dev/fb1
```

Use `sudo sh deploy/install.sh web` instead for a browser-only installation. The script selects the executable for `armhf` or `arm64`, installs it in `/usr/local/bin` and starts a systemd service with video group access. Settings and rail data live under `/var/lib/train-monitor`.

For updates, extract a new bundle and run the installer again. It preserves the existing `/etc/default/train-monitor`. To switch between modes, edit `FRAMEBUFFER` in that file. An empty value enables browser-only mode.

```sh
sudo systemctl restart train-monitor
systemctl status train-monitor --no-pager
sudo journalctl -u train-monitor -n 30 --no-pager
```

### User service

Choose this method if your account can write to the framebuffer and you prefer a per-user installation. Check access with `test -w /dev/fb1 && echo writable`. Use a fresh installation or stop the existing instance first. Both units use the same port and display.

Run from the extracted directory. The example assumes the panel is `/dev/fb1`.

```sh
case "$(dpkg --print-architecture)" in
  armhf) binary=train-monitor-arm ;;
  arm64) binary=train-monitor-arm64 ;;
  *) echo "Unsupported architecture"; exit 1 ;;
esac
mkdir -p ~/.local/bin ~/.local/share/train-monitor ~/.config/systemd/user
install -m 755 "bin/$binary" ~/.local/bin/train-monitor.new
mv ~/.local/bin/train-monitor.new ~/.local/bin/train-monitor
install -m 644 deploy/train-monitor-user.service ~/.config/systemd/user/train-monitor.service
systemctl --user daemon-reload
systemctl --user enable --now train-monitor
systemctl --user status train-monitor --no-pager
```

To run without a login session, use `loginctl enable-linger "$USER"` if permitted. This affects all your user services. Confirm with `loginctl show-user "$USER" -p Linger`. On systems that require administrator approval, ask your administrator to enable lingering for the account.

The service reads overrides from `~/.config/train-monitor.env` and stores data in `~/.local/share/train-monitor`. For a new build, repeat the binary installation and move, then run `systemctl --user restart train-monitor`. View logs with `journalctl --user -u train-monitor -n 30 --no-pager` if your system retains per-user logs.

## Network access

Both service examples listen on port 8080 on all interfaces. **Anyone who can reach the settings page can change the commute by default.** Use a trusted LAN, keep the port off the public internet and avoid port forwarding. The app uses plain HTTP. You may set `MONITOR_PASSWORD` in the service environment file to enable Basic authentication with any username. Use a unique password and restrict the file to its owner with `chmod 600`.

For local-only access, set `LISTEN=127.0.0.1:8080` and restart the relevant service. For a phone on the same Wi-Fi, use the default `LISTEN=:8080` and open `http://raspberrypi.local:8080` with your actual hostname. If that fails, use the Pi’s LAN address from `hostname -I`.

## Verify operation

Open the page and allow the first schedule download and import to finish. Check **Data sources** and confirm that both journeys are headed toward your destination. A busy or older Pi can take some time to import the full regional feed. Keep the system clock synchronized. The board always uses JST, regardless of the OS timezone.

| Symptom | What to check |
| --- | --- |
| Service restarts repeatedly | Check the service log, the display mode, video group permissions and whether another instance owns port 8080. |
| Screen too dim | Turn off **Dim between 22:00 and 06:00** in settings and save. It reduces brightness to a quarter of the daytime value, with a 5% floor. |
| Brightness control only changes pixel colors | This is the default. The system unit also supports `BACKLIGHT=/sys/class/backlight/your-device` if the device has positive maximum brightness and the service can write its brightness file. |
| Missing live delays | Check the clock and internet connection. A dash means there are no sufficiently recent observations. Overnight coverage can be sparse. |
| Blinking cursor on the board | If tty1 is mapped to the panel on fb1, use the optional cursor service below. It keeps login available. |

### Hide the tty1 cursor

Use this optional service on a dedicated LCD where tty1 shares `/dev/fb1` with the board. It hides the tty1 cursor and, when available, disables the kernel's framebuffer cursor blink timer. That timer affects all framebuffer consoles on the Pi. SSH and console login remain available.

From the extracted directory, install or update the service. Restarting it applies changes even when an older version is already enabled.

```sh
sudo install -m 644 deploy/train-monitor-cursor.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable train-monitor-cursor.service
sudo systemctl restart train-monitor-cursor.service
```

On a supported display, `cat /sys/class/graphics/fbcon/cursor_blink` should print `0` while the service runs. If the control is missing, read-only or reports `-1`, the service still hides the tty1 cursor. If the framebuffer was not ready at startup, restart the service once the LCD is active.

Run `sudo systemctl disable --now train-monitor-cursor.service` to show the cursor again. The service also tries to restore the blink state it observed at startup. The monitor repairs a cleared cursor cell on the next frame.

## Stop the monitor

For the system service, run `sudo systemctl disable --now train-monitor`. For the user service, run `systemctl --user disable --now train-monitor`. Stop the optional cursor unit separately if you installed it. These commands preserve your settings and the cached timetable.
