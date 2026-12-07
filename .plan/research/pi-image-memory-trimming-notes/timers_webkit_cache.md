# Daily timers (logrotate, dpkg-db-backup, others) and WPE WebKit / Cog disk cache control on a trixie kiosk with overlayroot

Method note: most findings come from reading primary sources directly: Debian trixie package sources on sources.debian.org (logrotate 3.22.0-1, dpkg 1.22.22, man-db 2.13.1-1, e2fsprogs 1.47.2-3, util-linux 2.41.5-0+deb13u1, apt 3.0.4, systemd 257.13-1~deb13u1, cog 0.18.4-1, wpewebkit 2.48.3-1), the Cog git tag 0.18.4, and WebKit `main` on GitHub. WebKit code was read from `main`, not the 2.48.3 tag, so directory names and constants should be confirmed on the device (commands are in Gaps).

## A1. What logrotate.timer and dpkg-db-backup.timer do on trixie, what they write, and whether masking them is safe

### Takeaway
On an overlayroot device, both timers only touch small files, and their changes sit in the tmpfs upper layer until reboot. dpkg-db-backup writes something only when `/var/lib/dpkg/status` (or diversions, statoverride, arch, alternatives) differs from the last backup, which mainly happens after an apt upgrade. logrotate updates its state file every day and rotates the apt and dpkg logs monthly. On overlayfs, rotating a log copies the whole file up into RAM. Masking either timer is safe for a device that is reimaged or reset at reboot. Both jobs are maintenance conveniences, not correctness requirements. The cleaner option is to run them, if at all, inside the weekly upgrade while the overlay is off.

### Cited Findings
- **logrotate.timer (trixie, logrotate 3.22.0-1):** `OnCalendar=daily`, `RandomizedDelaySec=1h`, `Persistent=true`, `WantedBy=timers.target`. The service runs `/usr/sbin/logrotate /etc/logrotate.conf` as a oneshot with `Nice=19`, idle-ish IO priority, `ProtectSystem=full`, `PrivateTmp=true` and `RequiresMountsFor=/var/log`. — [logrotate.timer](https://sources.debian.org/src/logrotate/3.22.0-1/examples/logrotate.timer/), [logrotate.service](https://sources.debian.org/src/logrotate/3.22.0-1/examples/logrotate.service/)
- Debian builds logrotate with state file `/var/lib/logrotate/status`, which is rewritten on every run. — [debian/rules](https://sources.debian.org/src/logrotate/3.22.0-1/debian/rules/)
- Default `/etc/logrotate.conf` settings: `weekly`, `rotate 4`, `create`, `compress` commented out (so off globally), then `include /etc/logrotate.d`. — [logrotate.conf](https://sources.debian.org/src/logrotate/3.22.0-1/examples/logrotate.conf/)
- dpkg ships logrotate rules for `/var/log/dpkg.log` and `/var/log/alternatives.log`: `monthly`, `rotate 12`, `compress`, `delaycompress`, `missingok`, `notifempty`, `create 644 root root`. — [dpkg.logrotate](https://sources.debian.org/src/dpkg/1.22.22/debian/dpkg.logrotate/), [dpkg.alternatives.logrotate](https://sources.debian.org/src/dpkg/1.22.22/debian/dpkg.alternatives.logrotate/)
- logrotate's examples directory also ships `btmp` and `wtmp` rules. — [logrotate examples dir](https://sources.debian.org/src/logrotate/3.22.0-1/examples/)
- **dpkg-db-backup.timer (dpkg 1.22.22):** `OnCalendar=daily`, `Persistent=true`, no randomized delay. The service is a oneshot running `/usr/libexec/dpkg/dpkg-db-backup`. A `cron.daily` fallback exits at once when systemd is running. — [timer](https://sources.debian.org/src/dpkg/1.22.22/debian/dpkg.dpkg-db-backup.timer/), [service](https://sources.debian.org/src/dpkg/1.22.22/debian/dpkg.dpkg-db-backup.service/), [cron.daily](https://sources.debian.org/src/dpkg/1.22.22/debian/dpkg.cron.daily/)
- **What dpkg-db-backup writes:**
  - It works in `/var/backups` and compares `arch status diversions statoverride` in `/var/lib/dpkg` against `dpkg.<db>.0`.
  - Only if one of them changed, it copies all four with `cp -p` and rotates them with `savelog -c 7` (7 generations).
  - Separately, it tars `/var/lib/dpkg/alternatives` into `alternatives.tar` and rotates that with `savelog -c 7`, but only if `tar -d` shows a difference.
  - If nothing changed, it writes nothing.
  - [dpkg-db-backup.sh](https://sources.debian.org/src/dpkg/1.22.22/src/dpkg-db-backup.sh/)
- **systemd `Persistent=`:** "the time when the service unit was last triggered is stored on disk. When the timer is activated, the service unit is triggered immediately if it would have been triggered at least once during the time when the timer was inactive". It only applies to `OnCalendar=` timers. — [systemd.timer(5), systemd 257 source](https://sources.debian.org/src/systemd/257.13-1~deb13u1/man/systemd.timer.xml/)

### Inferences
- **dpkg-db-backup on this device:**
  - The overlay is reset at every reboot, and the weekly upgrade changes `/var/lib/dpkg/status`. If the upgrade runs with the overlay off and does not refresh `/var/backups`, the lower layer's `/var/backups/dpkg.status.0` stays stale relative to `status`.
  - The first daily run after each boot would then copy `status`, `diversions`, `statoverride` and `arch` into the tmpfs.
  - `savelog` renames and gzips the 7 older generations, and each renamed lower-layer file is copied up into RAM.
  - Expected cost: roughly the size of `status` (typically 1–3 MB on a Lite system; not measured), plus small gzip files and the alternatives tar. This repeats after every reboot.
  - Masking is safe. The backups only help recover a corrupted dpkg database by hand, and dpkg also keeps `/var/lib/dpkg/status-old`.
  - Alternative: run `/usr/libexec/dpkg/dpkg-db-backup` at the end of the weekly upgrade while the overlay is off, so the backup is updated on the SD card and the daily run becomes a no-op.
- **logrotate on this device:**
  - Every run rewrites `/var/lib/logrotate/status` (KB-sized) into the tmpfs.
  - Rotating a lower-layer log (for example `dpkg.log`, `apt/history.log`, `apt/term.log`) on overlayfs triggers a copy-up of the whole file. Gzipping and `create` add new files in RAM.
  - With volatile journald and no rsyslog, `/var/log` holds little apart from apt and dpkg logs, so the cost is small (tens to hundreds of KB) but not zero.
  - The real risk of masking: if the weekly upgrade runs with the overlay off, `dpkg.log` and the apt logs grow on the SD card forever (a few hundred KB per upgrade, so years to matter). Mitigation: run `logrotate /etc/logrotate.conf` in the weekly upgrade script with the overlay off, then mask the timer.
- **Persistent timers and stamp files:** stamp files live in `/var/lib/systemd/timers/` (systemd default; path not re-verified here). On overlayroot they are lost at reboot unless they exist in the image. So `Persistent=true` catch-up behavior on this device depends on whether the image contains stamps. With weekly reboots, each daily timer still fires about once a day either way.

### Gaps
- Whether Raspberry Pi OS trixie Lite installs rsyslog or other log producers into `/var/log` was not verified. Check on the device with `ls -la /var/log`, `dpkg -l rsyslog`.
- Whether logrotate rotates a log with no state entry on its first run after the state file is lost (here, after each reboot) was not verified in logrotate source. Test it.
- Actual size of `/var/lib/dpkg/status` on the D-Lite image not measured (`ls -l /var/lib/dpkg/status /var/backups`).

## A2. Other default Debian trixie timers that write to disk (man-db, apt-daily, tmpfiles-clean, fstrim, e2scrub)

### Takeaway
- **Writes to the rootfs, so costs RAM under overlayroot:**
  - man-db (daily `mandb` updates of `/var/cache/man`).
  - apt-daily and apt-daily-upgrade, but only if APT::Periodic is configured. If it is, `apt update` writes package lists (tens of MB) into RAM.
- **Harmless:**
  - systemd-tmpfiles-clean (only deletes).
  - fstrim (weekly discard, no file writes).
  - e2scrub_all (weekly, LVM-only, does nothing without LVM).

### Cited Findings
- **man-db.timer:** `OnCalendar=daily`, `RandomizedDelaySec=12h`, `Persistent=true`. The service recreates `/var/cache/man` if missing and runs `mandb --quiet` as the cache owner, at `Nice=19` and idle IO class. — [man-db.timer](https://sources.debian.org/src/man-db/2.13.1-1/init/systemd/man-db.timer/), [man-db.service.in](https://sources.debian.org/src/man-db/2.13.1-1/init/systemd/man-db.service.in/)
- **apt-daily.timer:** `OnCalendar=*-*-* 6,18:00`, `RandomizedDelaySec=12h`, `Persistent=true`. **apt-daily-upgrade.timer:** `OnCalendar=*-*-* 6:00`, `RandomizedDelaySec=60m`, `Persistent=true`. — [apt-daily.timer](https://sources.debian.org/src/apt/3.0.4/debian/apt-daily.timer/), [apt-daily-upgrade.timer](https://sources.debian.org/src/apt/3.0.4/debian/apt-daily-upgrade.timer/)
- `apt.systemd.daily` reads `APT::Periodic::Enable` (default 1) and `APT::Periodic::Update-Package-Lists`, `Download-Upgradeable-Packages`, `Unattended-Upgrade`, `AutocleanInterval` (all default 0). — [apt.systemd.daily](https://sources.debian.org/src/apt/3.0.4/debian/apt.systemd.daily/)
- **systemd-tmpfiles-clean.timer:** `OnBootSec=15min`, `OnUnitActiveSec=1d` (not a calendar timer). — [systemd-tmpfiles-clean.timer](https://sources.debian.org/src/systemd/257.13-1~deb13u1/units/systemd-tmpfiles-clean.timer/)
- **fstrim.timer:** `OnCalendar=weekly`, `RandomizedDelaySec=100min`, `Persistent=true`, `ConditionVirtualization=!container`. Debian's util-linux rules install and enable it through `dh_installsystemd -putil-linux fstrim.timer`. — [fstrim.timer](https://sources.debian.org/src/util-linux/2.41.5-0+deb13u1/sys-utils/fstrim.timer/), [util-linux debian/rules](https://sources.debian.org/src/util-linux/2.41.5-0+deb13u1/debian/rules/)
- **e2scrub_all.timer:** `OnCalendar=Sun *-*-* 03:10:00`, `Persistent=true`. The service has `ConditionCapability=CAP_SYS_ADMIN`. The script only scrubs ext2/3/4 filesystems on LVM (by snapshotting them with `lvs`/`lvcreate`) and reports "can't find lvcreate --- is lvm2 installed?" when LVM is missing. — [e2scrub_all.timer.in](https://sources.debian.org/src/e2fsprogs/1.47.2-3/scrub/e2scrub_all.timer.in/), [e2scrub_all.service.in](https://sources.debian.org/src/e2fsprogs/1.47.2-3/scrub/e2scrub_all.service.in/), [e2scrub_all.in](https://sources.debian.org/src/e2fsprogs/1.47.2-3/scrub/e2scrub_all.in/)

### Inferences
- **man-db:** worth masking, or removing man-db from the image (`apt purge man-db`), on a display-only device. `mandb` writes or updates `/var/cache/man/index.db` and per-locale databases. If the image ships with an outdated or missing cache, every boot cycle may rebuild it into the tmpfs (possibly a few MB). Also check the `man-db/auto-update` debconf setting, which controls rebuilding through the dpkg trigger during upgrades.
- **apt-daily / apt-daily-upgrade:** no-ops with Debian defaults (all Periodic intervals 0). If unattended-upgrades or a `20auto-upgrades` file sets them, `apt update` would write `/var/lib/apt/lists` (tens of MB with the Debian and Raspberry Pi repos) into RAM. D-Lite already runs its own weekly upgrade, so masking both is safe and removes surprises. Verify with `apt-config dump | grep Periodic`.
- **systemd-tmpfiles-clean:** harmless and useful, since it only removes aged files from `/tmp` and `/var/tmp` (freeing tmpfs). Keep it.
- **fstrim:** harmless for RAM. It discards free blocks on mounted filesystems that support it (SD card `/data`, maybe root) and writes no files except journal lines and the timer stamp. Keep it, or mask it if the SD card controller misbehaves with discard.
- **e2scrub_all:** harmless. Without LVM it exits after finding nothing (or logging that lvm2 is missing). It can be masked to save one wakeup a week.

### Gaps
- Not verified whether Raspberry Pi OS adds its own timers (for example rpi-specific ones) or ships man-db, unattended-upgrades or apt Periodic config. Check with `systemctl list-timers --all` and `apt-config dump | grep -i periodic` on the image.
- `e2scrub_reap.service` (runs at boot) was not reviewed.

## B1. Where WPE WebKit stores the disk cache and other website data under Cog 0.18.4 (Debian trixie)

### Takeaway
- **Which WebKit API Cog uses:** Debian's cog 0.18.4-1 builds against `libwpewebkit-2.0-dev`, so it uses the 2022 GLib API (`COG_USE_WPE2=1`). In normal (non-automation) mode it creates `webkit_network_session_new(NULL, NULL)`, a persistent session with WebKit's default directories.
- **Base directories:** `$XDG_CACHE_HOME/<prgname>` and `$XDG_DATA_HOME/<prgname>`. `prgname` is normally `cog`.
- **Cache directory (`$XDG_CACHE_HOME/cog/`) contents:**
  - `WebKitCache/` (HTTP disk cache, with a `Version NN` subdirectory)
  - `CacheStorage/` (DOM Cache API)
  - `MediaCache/`
  - HSTS storage, and possibly `AlternativeServices/`
- **Data directory (`$XDG_DATA_HOME/cog/`) contents:**
  - `localstorage`, `indexeddb` (or `databases/indexeddb`), `serviceworkers`
  - `storage`, `itp`, `mediakeys`, `deviceidhashsalts`
  - Cookies stay in memory unless `--cookie-jar` is passed.

### Cited Findings
- Debian trixie versions: cog 0.18.4-1, wpewebkit 2.48.3-1 (main archive; trixie-security may carry newer 2.48/2.50 builds, not checked). — [sources.debian.org cog](https://sources.debian.org/src/cog/), [sources.debian.org wpewebkit](https://sources.debian.org/src/wpewebkit/)
- Debian cog build-depends on `libwpewebkit-2.0-dev`. Cog's meson build defines `COG_USE_WPE2=1` when the `wpe-webkit-2.0` API is used, and `wpe_api=auto` tries 2.0 first. — [cog debian/control](https://sources.debian.org/src/cog/0.18.4-1/debian/control/), [cog meson.build](https://github.com/Igalia/cog/blob/0.18.4/meson.build)
- Cog 0.18.4 launcher code:
  - With WPE2, the network session is created only when not automated: `if (!launcher->automated) launcher->network_session = webkit_network_session_new(NULL, NULL);`
  - The legacy (pre-2.0 API) path instead builds a `WebKitWebsiteDataManager` with `is-ephemeral = automated` and `base-data-directory = g_get_user_data_dir()/prgname`, `base-cache-directory = g_get_user_cache_dir()/prgname`.
  - [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)
- WebKit `webkit_network_session_new(data_directory, cache_directory)`: "If %NULL is passed, the default directory will be passed to #WebKitWebsiteDataManager". `webkit_network_session_get_default()` is the same call with NULL arguments. `webkit_network_session_new_ephemeral()` creates a session with an ephemeral data manager. — [WebKitNetworkSession.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/API/glib/WebKitNetworkSession.cpp)
- Default base directories: `defaultBaseCacheDirectory = userCacheDirectory()/programName()` and `defaultBaseDataDirectory = userDataDirectory()/programName()`. `programName()` is `g_get_prgname()`, with a `"wpe"` fallback on WPE. — [WebsiteDataStoreGLib.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/WebsiteData/glib/WebsiteDataStoreGLib.cpp)
- Subdirectory names, set via `WebsiteDataStoreConfiguration` built from the base directories (`main` branch; each has per-platform `#if` variants):
  - Network cache `"WebKitCache"`, CacheStorage `"CacheStorage"`, MediaCache `"MediaCache"`, AlternativeServices under the cache directory.
  - IndexedDB `"indexeddb"` or `"databases/indexeddb"`, service workers `"serviceworkers"`, local storage `"local"` or `"localstorage"`, general storage `"storage"`, ITP `"itp"`, media keys `"mediakeys"` under the data directory.
  - HSTS directly in the cache base directory (`""`) on GLib.
  - [WebsiteDataStore.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/WebsiteData/WebsiteDataStore.cpp), [WebsiteDataStoreConfiguration.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/WebsiteData/WebsiteDataStoreConfiguration.cpp)
- The network cache adds a versioned subdirectory `"Version " + Storage::version`. — [NetworkCacheStorage.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/NetworkProcess/cache/NetworkCacheStorage.cpp)
- **Older API (pre-2.40 / WPE 1.x, `WebKitWebContext` + `WebKitWebsiteDataManager` constructed by the app; not what Debian's cog uses):** the manager filled in `localstorage`, `databases/indexeddb`, `databases`, `itp`, `serviceworkers` under the data dir, and disk cache plus HSTS at the cache base, with `applications` and `CacheStorage` subdirectories. — [WebKitWebsiteDataManager.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/API/glib/WebKitWebsiteDataManager.cpp)
- Cog cookies: persistent cookies only with `--cookie-jar` (default path `$XDG_DATA_HOME/<prgname>/cookies.<format>`). Cookies cannot be persisted in automation mode. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)
- Cog also uses `$XDG_CACHE_HOME/<prgname>/filters` for compiled content filters when `--content-filter` is given. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)

### Inferences
- With the agent's XDG variables, expect `/run/d-lite/browser/<cache>/cog/WebKitCache/Version NN/` to hold most of the ~32 MB measured. Photo images refreshed via XHR and 4 full reloads a day are exactly what fills the HTTP cache.

### Gaps
- Exact directory names in 2.48.3 were not checked against the 2.48 tag. Verify on the device with `find /run/d-lite/browser -maxdepth 4 -type d` and `du -sh /run/d-lite/browser/*/cog/*`.

## B2. Cog 0.18 flags, env vars and config relevant to cache and website data

### Takeaway
- No Cog 0.18 flag sets a cache directory, cache size, private or ephemeral mode, or cache model, except two:
  - `--doc-viewer`: cache model DocumentViewer, which sets disk cache capacity to 0.
  - `--automation`: ephemeral session, but it forces `about:blank` and expects a WebDriver client, so it cannot be used for a kiosk.
- `--web-mem-limit` and `--net-mem-limit` drive WebKit's memory-pressure handler. They do not touch tmpfs usage.
- `--config` only applies `[websettings]` (WebKitSettings), and none of those settings control the disk cache.
- Directories can only be moved through `XDG_CACHE_HOME` / `XDG_DATA_HOME` (and prgname).

### Cited Findings
- **Cog 0.18.4 main options:**
  - `--version`, `--print-appid`, `--scale`, `--device-scale`
  - `--doc-viewer` ("Document viewer mode ... reduces memory usage at the cost of reducing caching of resources loaded from the network")
  - `-d/--dir-handler`, `--webprocess-failure` (error-page|exit|exit-ok|restart), `-C/--config`, `-b/--bg-color`, `-P/--platform`, `-O/--platform-params`
  - `--web-extensions-dir`, `--ignore-tls-errors`, `-F/--content-filter`
  - `-s/--enable-sandbox` (non-WPE2 only), `--automation`, `--proxy`, `--ignore-host`, `--gamepad`
  - Option groups: cookies (`--cookie-store`, `--cookie-add`, `--cookie-jar`), memory limits (`--web-mem-limit`, `--web-check-interval`, `--web-conservative-threshold`, `--web-strict-threshold`, `--web-kill-threshold`, and the `--net-*` equivalents), permissions (`--set-permissions`), websettings (generated `--enable-*` etc. from WebKitSettings properties), and `--features`.
  - [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c), [cog.1](https://github.com/Igalia/cog/blob/0.18.4/data/cog.1)
- `--doc-viewer` calls `webkit_web_context_set_cache_model(web_context, WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER)`. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)
- `--automation` is detected in `main()` before the launcher is created (`COG_SESSION_AUTOMATED`). In automated mode the launcher loads `uri = "about:blank"`, ignoring the URL argument. With WPE2 no network session is created, and cookie, proxy and cookie-jar options are rejected ("Cannot set persistent cookies in automation mode"). — [cog.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog.c), [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)
- For a web view with `is-controlled-by-automation`, WebKit uses `webkit_web_context_get_network_session_for_automation()`. Otherwise, with no session, it uses `webkit_network_session_get_default()`. — [WebKitWebView.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/API/glib/WebKitWebView.cpp)
- Memory-pressure options call `webkit_memory_pressure_settings_set_memory_limit`, `..._set_poll_interval` and the threshold setters on `WebKitMemoryPressureSettings`. Web settings go to `WebKitWebContext` `memory-pressure-settings`, network settings to the network process. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c), [cog-shell.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/core/cog-shell.c)
- `--config` key file: only the `websettings` group is applied, via `cog_webkit_settings_apply_from_key_file`. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)
- URL can come from `COG_URL` when no argument is given. No other cache-related env var appears in the launcher. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)

### Inferences
- **`--enable-page-cache=false` (already used)** disables the back/forward page cache, which is a WebKitSettings property. It does not affect the HTTP disk cache.
- **`--web-mem-limit=120` "made no difference"** is consistent with the code. tmpfs pages are shmem, not process RSS, so memory-pressure handling neither sees nor frees them. It only purges in-process caches and kills or reclaims web-process memory.
- **`--doc-viewer` using more memory after reloads:** one possible explanation is that DocumentViewer also shrinks WebCore's in-memory caches, so resources are re-fetched and re-decoded on each reload. That increases allocation churn and fragmentation in the web process even though the disk cache is 0. Not verified.

### Gaps
- No upstream Cog release newer than 0.18.5 was checked for new cache or ephemeral flags (tag 0.18.5 exists; `main` not reviewed).
- No WebKit env var that disables the network cache was found. A full search was not done.

## B3. WPE WebKit API controls: ephemeral sessions, cache model, disk cache size

### Takeaway
- **Ephemeral session:** a `WebKitNetworkSession` created with `webkit_network_session_new_ephemeral()` never opens the network disk cache, because the NetworkProcess only creates `NetworkCache::Cache` for non-ephemeral sessions. It keeps cookies and storage in memory, so nothing is written to `XDG_*` directories.
- **Cache size:** the disk cache size cannot be set directly through the API. It comes from the cache model and the free space on the cache directory's filesystem.
- **Default on a small tmpfs:** the default model (WEB_BROWSER) on a filesystem with less than about 1 GB free gives a **100 MB** cap, which is larger than a small tmpfs. DOCUMENT_VIEWER gives **0**. DOCUMENT_BROWSER gives 20–75 MB.
- **Ephemeral mode needs C:** Cog 0.18 exposes ephemeral mode only through `--automation`, which is unusable here. Using it requires a small Cog patch or a custom C launcher.

### Cited Findings
- **NetworkSession** opens the disk cache only inside `if (!m_sessionID.isEphemeral()) { ... m_cache = NetworkCache::Cache::open(networkCacheDirectory, ...) }`. — [NetworkSession.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/NetworkProcess/NetworkSession.cpp)
- `WebKitWebsiteDataManager:is-ephemeral`: an ephemeral manager "will never persist" website data, and the directory configuration is not needed. The getters return NULL for the disk cache and local storage directories when ephemeral. — [WebKitWebsiteDataManager.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/API/glib/WebKitWebsiteDataManager.cpp)
- Disk cache capacity is computed from `FileSystem::volumeFreeSpace(cachePath)` divided by `KB * 1000` (≈MB), then `calculateURLCacheDiskCapacity(cacheModel, freeMB)`. It is recalculated by `updateCapacity()`. — [NetworkCache.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/NetworkProcess/cache/NetworkCache.cpp)
- `calculateURLCacheDiskCapacity` by cache model and free space:

  | Cache model | Free space | Disk cache cap |
  |---|---|---|
  | DocumentViewer | any | 0 |
  | DocumentBrowser | ≥16384 MB | 75 MB |
  | DocumentBrowser | ≥8192 MB | 40 MB |
  | DocumentBrowser | ≥4096 MB | 30 MB |
  | DocumentBrowser | less | 20 MB |
  | PrimaryWebBrowser | ≥16384 MB | 1 GB |
  | PrimaryWebBrowser | ≥8192 MB | 500 MB |
  | PrimaryWebBrowser | ≥4096 MB | 250 MB |
  | PrimaryWebBrowser | ≥2048 MB | 200 MB |
  | PrimaryWebBrowser | ≥1024 MB | 150 MB |
  | PrimaryWebBrowser | less | 100 MB |

  [CacheModel.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/Shared/CacheModel.cpp)
- `webkit_web_context_set_cache_model`: WEBKIT_CACHE_MODEL_DOCUMENT_VIEWER maps to DocumentViewer, WEB_BROWSER to PrimaryWebBrowser, DOCUMENT_BROWSER to DocumentBrowser. "The default value is WEBKIT_CACHE_MODEL_WEB_BROWSER." — [WebKitWebContext.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/API/glib/WebKitWebContext.cpp)
- `webkit_network_session_new_ephemeral()` and `webkit_network_session_is_ephemeral()` exist in the 2.0 API. — [WebKitNetworkSession.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/UIProcess/API/glib/WebKitNetworkSession.cpp)

### Inferences
- **Current behavior:** with Cog's default WEB_BROWSER model and the cache in a /run-backed tmpfs (well under 1 GB free on a 512 MB Pi), WebKit targets a 100 MB disk cache. That is more than the tmpfs could reasonably spare, so the cache grows until 100 MB or until the tmpfs fills. When the tmpfs fills, writes fail, and WebKit is expected to treat cache-store failures as non-fatal (not verified).
- **Ephemeral trade-off:** the in-process WebCore memory cache still works within one page lifetime. Every full reload (4 times a day) and every midnight restart then re-downloads all photos, scripts and CSS without conditional revalidation. That is maybe tens of MB per reload over Wi-Fi, which is negligible for a home network. XHR image refreshes already fetch new content. DAKboard pages mostly use cookie-less public `display_url` access, but if they rely on localStorage across reloads, it still works within one Cog process lifetime because ephemeral storage lives in memory.
- **DocumentBrowser model (20 MB cap on small filesystems):** would be a middle ground, but Cog has no flag for it, so it would also need a patch.

### Gaps
- Not verified whether 2.48.3's DocumentViewer model leaves the network `Cache` object enabled with capacity 0, or skips it.
- Behavior of the network cache on ENOSPC was not checked in source.

## B4. Simplest practical approach to bound or stop disk cache growth in the tmpfs

### Takeaway
The three options below need no cgo and no Cog patch, and can be combined. A Cog patch (B3) is the other route:

1. **Dedicated small tmpfs for the cache directory (best):** put `XDG_CACHE_HOME` on a tmpfs with `size=16M` (or similar). Example: a systemd `.mount` unit, `tmpfs /run/d-lite/browser/cache tmpfs size=16m,mode=0700,uid=...`.
   - This is a hard RAM ceiling.
   - It also makes WebKit compute free space from the small volume. The cap is still 100 MB, because the lowest bracket is "<1024 MB", so the tmpfs size is the real limit.
2. **Wipe the cache directory before each Cog start:** `rm -rf $XDG_CACHE_HOME/cog` at the agent's midnight restart. This bounds growth to one day of reloads but not within the day.
3. **`--doc-viewer`:** disk cache 0, but it was measured to raise memory after reloads, so it is not preferred.

For true "no disk cache", patch Cog. In `cog_launcher_constructed`, use `webkit_network_session_new_ephemeral()` instead of `webkit_network_session_new(NULL, NULL)`, for example behind a new flag or env var. Packaging a patched cog is extra work, and the "no cgo without asking" rule does not cover C patches to a packaged program, but the owner should decide.

### Cited Findings
- Cog with WPE2 calls `webkit_network_session_new(NULL, NULL)` unconditionally in non-automation mode, so the default directories under `XDG_CACHE_HOME`/`XDG_DATA_HOME` apply. — [cog-launcher.c @0.18.4](https://github.com/Igalia/cog/blob/0.18.4/launcher/cog-launcher.c)
- Capacity is derived from the free space of the volume holding the cache path, with a 100 MB floor for the default model below about 1 GB free. — [NetworkCache.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/NetworkProcess/cache/NetworkCache.cpp), [CacheModel.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/Shared/CacheModel.cpp)
- An ephemeral session never opens the disk cache. — [NetworkSession.cpp](https://github.com/WebKit/WebKit/blob/main/Source/WebKit/NetworkProcess/NetworkSession.cpp)

### Inferences
- **Recommended combination:**
  - Separate tmpfs mounts (or `size=` limits) for the cache and data XDG directories. Cache 8–16 MB, data 2–4 MB, since DAKboard needs little localStorage.
  - Plus `rm -rf` of the cache directory before each Cog launch.
  - This bounds browser tmpfs RAM to a known number and keeps some cross-reload caching (photos that repeat).
  - tmpfs only consumes RAM for pages actually used, so a 16 MB limit costs nothing until it is filled.
- **Why the ~32 MB is not just the cache:** the measured ~32 MB of shmem may include Cog/WebKit shared memory (for example DMA-buf and SHM buffers, and the WebKit JIT and IPC shared memory). The tmpfs files alone should be checked with `du -sh` to separate them.
- **Cache and memory pressure:** tmpfs pages can be swapped only if swap or zram exists. Otherwise they are pinned in RAM, which matters more on the 512 MB Zero 2 W than the CPU cost of re-downloading images.

### Gaps
- No test data on how WebKit behaves when its cache volume is full (errors, logs, performance). Test on the Pi by filling a small tmpfs.
- Breakdown of the measured ~32 MB shmem between tmpfs files and other shared memory not available. Measure with `du -sh /run/d-lite/browser/*` versus `Shmem` in `/proc/meminfo` and the browser's `/proc/<pid>/smaps_rollup`.
