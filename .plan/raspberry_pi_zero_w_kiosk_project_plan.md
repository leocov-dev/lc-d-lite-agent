# Raspberry Pi Zero W Kiosk Device

## Project Plan and Architecture

**Status:** Initial architecture defined; implementation decisions
documented\
**Target hardware:** Raspberry Pi Zero W\
**Primary purpose:** A low-cost, headless HDMI kiosk that receives image
content and metadata from a remote management server.

------------------------------------------------------------------------

## 1. Project overview

The project is a dedicated kiosk appliance based on a Raspberry Pi Zero
W. It boots directly into its kiosk function, displays full-screen
1920×1080 images over HDMI, and receives content and instructions from a
remote management server.

The device is intended to require no keyboard, monitor configuration,
SSH session, or manual operating-system setup after deployment. Initial
network and device configuration is performed through a local captive
portal.

The system has two operating modes:

1.  **Commissioning mode:** The device creates a temporary Wi-Fi access
    point and hosts a captive portal. An installer configures Wi-Fi,
    kiosk metadata, the management server, and a registration code.
2.  **Normal mode:** The device joins the configured Wi-Fi network,
    registers with the management server, maintains an MQTT connection,
    downloads image updates over HTTPS, and displays them over HDMI.

The operating system is designed to be mostly read-only. Persistent
writes are limited to device configuration and credentials. Temporary
data, logs, and downloaded images are held in RAM.

## 2. Settled design decisions

  -----------------------------------------------------------------------
  Area                                Decision
  ----------------------------------- -----------------------------------
  Hardware                            Raspberry Pi Zero W, 512 MB RAM

  Operating system                    Raspberry Pi OS Lite, 32-bit

  Display                             HDMI, 1920×1080

  Provisioning                        Local Wi-Fi access point and
                                      captive portal

  Portal availability                 First boot and recovery only

  Wi-Fi management                    NetworkManager

  Device identity                     UUID generated automatically on
                                      first boot

  Device registration                 Installer enters a server-issued
                                      pairing code

  Kiosk metadata                      Kiosk name configured through the
                                      portal

  Management server                   Server URL configured through the
                                      portal

  Image format                        PNG

  Image delivery                      HTTPS download

  Messaging and commands              MQTT over TLS

  Application                         Custom Go utilities

  Service management                  systemd

  Filesystem                          Read-only root and boot, with
                                      persistent device configuration

  Runtime storage                     RAM-backed temporary files, logs,
                                      and image buffers

  Recovery                            Power cycle. Setup mode starts
                                      only when the saved network is
                                      unreachable at power-up; no
                                      outage timer (decided 2026-11-29)

  Owner access                        Home OSS project for tinkerers:
                                      user admin, key-only SSH with
                                      keys from the portal, console
                                      password, maintenance toggle
  -----------------------------------------------------------------------

## 3. Hardware and operating system

### Raspberry Pi Zero W

**Decision (2026-12-01):** the target is the Zero 2 W only. Original Zero W
(single-core ARM11) support is a future stretch goal. "Zero W" throughout
this plan means the Zero 2 W unless stated. The `GOARM=6` build keeps the
original board possible, but it is not tested or tuned for.

The Zero W provides:

-   Integrated 2.4 GHz Wi-Fi.
-   Native mini-HDMI output.
-   512 MB RAM.
-   Low cost and low power consumption.

The Zero W is adequate for a lightweight Linux application, network
communications, PNG decoding, and HDMI display output. Its limited CPU
performance and 2.4 GHz Wi-Fi throughput are important constraints and
should be tested early.

### Operating system

Use Raspberry Pi OS Lite, 32-bit, as the base. Build a custom image that
includes the kiosk software, provisioning service, system configuration,
and startup services.

The production image should avoid a desktop environment and unnecessary
background services.

Potential image-building tools:

-   **pi-gen:** Familiar Raspberry Pi OS image build system; a
    reasonable starting point for a customized Lite image.
-   **rpi-image-gen:** Worth evaluating if a more immutable
    embedded-style image is desired.

Keep development and production configurations separate. A development
image can include SSH, writable storage, and verbose logging. The
production image should use the read-only configuration and automatic
startup behavior.

## 4. First-boot commissioning portal

The captive portal is a device commissioning interface, not merely a
Wi-Fi password page.

### Information collected

  ------------------------------------------------------------------------
  Field                                     Required Notes
  --------------------- ---------------------------- ---------------------
  Kiosk name                                     Yes Human-readable
                                                     instance name, such
                                                     as `Lobby Display`

  Wi-Fi SSID                                     Yes Selected from scanned
                                                     networks

  Wi-Fi password                 Yes, where required Saved in a
                                                     NetworkManager
                                                     connection profile

  Management server URL                          Yes HTTPS server address

  Registration code                              Yes One-time code issued
                                                     by the management
                                                     server

  Device UUID                              Generated Created automatically
                                                     and shown for
                                                     reference
  ------------------------------------------------------------------------

The UUID should not normally be entered by the installer. Generate a
UUID v4 once and preserve it across reboots and application updates.

### Commissioning sequence

1.  On first boot, detect that no completed provisioning configuration
    exists.
2.  Generate and persist a device UUID.
3.  Start a setup access point with a device-specific SSID, for example
    `Kiosk-Setup-XXXX`.
4.  Host a captive portal accessible from a phone or computer.
5.  Scan for nearby Wi-Fi networks and present them for selection.
6.  Collect the kiosk name, Wi-Fi credentials, management server URL,
    and registration code.
7.  Validate the Wi-Fi credentials by attempting to connect.
8.  Validate that the management server can be reached over HTTPS.
9.  Submit the device identity and pairing code to the server.
10. Receive device-specific authentication credentials and initial
    configuration.
11. Save the completed configuration to persistent storage.
12. Stop the setup access point and enter normal operating mode.

The device should not be considered commissioned until the server
accepts the pairing code.

### Portal behavior

-   The portal is active during first-time setup and recovery only.
-   It is not continuously exposed on the normal Wi-Fi network.
-   The setup access point runs in exclusive AP-only mode: the radio is
    either the setup AP or the Wi-Fi client, never both. While the
    kiosk tests new Wi-Fi credentials the installer's phone drops off
    the setup network; on failure the AP comes back with the error.
-   Decided (2026-11-28): concurrent AP + client (a virtual AP
    interface on the client's channel) is not implemented for now.
    Spike 5 showed it works on BCM43430A1, but it adds firmware and
    start-order risk. Revisit only if the phone drop proves a real
    usability problem. See `.plan/zero-w-spike-results.md` (Spike 5).
-   The portal should show clear validation errors and should not
    discard the last working configuration when a replacement
    configuration fails.

### Existing provisioning software to evaluate

Potential starting points include:

-   **pi-wifi-setup:** A Python project intended to provide Wi-Fi
    hotspot and setup-page behavior on Raspberry Pi hardware. Verify
    current maintenance, compatibility with the selected Raspberry Pi OS
    release, and support for the Zero W before adopting it.
-   **simplecaptiveportal:** A Go-based captive portal using
    NetworkManager. Verify hardware and OS compatibility.
-   **balena WiFi Connect:** An established captive-portal project.
    Confirm compatibility with the Zero W's onboard wireless interface
    and the intended OS before selecting it.

The portal may ultimately be small enough to implement as a
purpose-built service. Regardless of implementation, keep it independent
of the kiosk display application so that a display crash cannot prevent
device recovery.

## 5. Wi-Fi connection and recovery

Use NetworkManager for both setup access-point mode and normal Wi-Fi
client mode.

Recommended behavior:

  -----------------------------------------------------------------------
  Condition                           Device behavior
  ----------------------------------- -----------------------------------
  First boot, no saved Wi-Fi profile  Start setup portal

  Saved network available             Connect normally

  Saved network drops while running   Keep retrying indefinitely
                                      (NetworkManager autoconnect). Never
                                      enter setup mode on a timer

  Power-up, saved network not         Start setup mode (recommissioning)
  joinable within the boot join       and keep looking for the saved
  window                              network; rejoin it if it appears

  Wi-Fi connected but server          Keep Wi-Fi connection and retry
  unavailable                         server

  Replacement credentials fail        Preserve the previous working
  validation                          configuration
  -----------------------------------------------------------------------

A management-server outage must not cause the device to erase Wi-Fi
credentials or enter provisioning mode.

Decided (2026-11-29): there is no outage threshold and no recovery
button. Recovery is a power cycle: the owner moves the kiosk or changes
the network, then power cycles it, and a device that cannot join its
saved network at power-up starts the setup portal. The boot join window
must be long enough for a normal boot, and setup mode keeps watching for
the saved network so that a router booting slower than the Pi after a
whole-house power cut does not strand the kiosk in setup mode.

## 6. Device identity and server registration

### Device identity

Each kiosk has a stable identity independent of its network
configuration:

-   UUID generated locally during first boot.
-   Kiosk display name.
-   Hardware model identifier.
-   Application/software version.
-   Device-specific credential: a revocable device token issued at
    registration.

The UUID identifies the device; it is not a secret and must not be used
as its authentication credential.

### Pairing-code registration

Use a one-time pairing code issued by the management server.

Suggested flow:

1.  An administrator creates or obtains a pairing code from the
    management system.
2.  The installer enters the code in the captive portal.
3.  The device submits the code, UUID, kiosk name, hardware model,
    software version, and capabilities to the server over HTTPS.
4.  The server validates the code and associates the device with the
    appropriate account or group.
5.  The server issues a device token: an opaque, individually revocable
    bearer credential. The server stores only its hash.
6.  The device stores the token in persistent configuration storage.
7.  Subsequent server connections use the token: an HTTPS
    `Authorization: Bearer` header, and the MQTT password with the
    device UUID as username.

There is no device key pair or client certificate (no mTLS). The wire
format is defined in `protocol/` (`rest.md`, `mqtt.md`).

Pairing codes should be:

-   Single-use.
-   Time-limited, for example 15--30 minutes.
-   Bound to an account or device group.
-   Rate-limited against repeated guesses.

The device token must never leave the device except to authenticate
with the server, and must never be logged. Tokens must be individually
revocable. Re-registering a device with a new pairing code revokes its
previous token.

### Example registration request

``` http
POST /api/v1/devices/register
Content-Type: application/json
```

``` json
{
  "device_uuid": "a3c52f5e-8d71-4c4b-a901-2e3c6a7f8901",
  "device_name": "Lobby Display",
  "hardware_model": "raspberry-pi-zero-w",
  "software_version": "1.0.0",
  "capabilities": {
    "display_width": 1920,
    "display_height": 1080,
    "wifi": true
  },
  "pairing_code": "ABCD-1234"
}
```

This is an illustrative protocol, not an implemented API. The pairing
code should be transmitted only over verified HTTPS and should not be
logged.

## 7. Device-to-server communication

Use two complementary protocols:

### MQTT over TLS

Maintain a persistent MQTT connection for small messages and real-time
communication:

-   Registration and reconnect events.
-   Heartbeats and online/offline status.
-   Server-to-device commands.
-   Metadata and display instructions.
-   Notifications that a new image is available.
-   Device status, errors, and acknowledgements.

### HTTPS

Use HTTPS for larger or request/response transfers:

-   Downloading full-resolution PNG images.
-   Retrieving configuration.
-   Optional application or firmware update artifacts.

Avoid sending every full image as an MQTT payload. MQTT should notify
the device that content is available; the device should retrieve the
image over HTTPS.

### TLS termination (decided)

TLS for the management server is handled by a reverse proxy in front of
it (Caddy, Traefik, nginx, or a Kubernetes ingress) with a publicly
trusted certificate. The server itself speaks plain HTTP behind the
proxy and sets `TRUST_PROXY`. Devices validate the certificate against
the OS trust store; no custom CA is installed on kiosks. MQTT over TLS
follows the same model (proxy TLS termination or passthrough, or the
broker's own listener; settled in Phase 4).

TLS is not tested extensively for now. The portal accepts both
`https://` and `http://` server URLs (homelab servers on a LAN may run
plain HTTP); a bare host gets `https://`, and the NTP wait applies to
`https://` only. An end-to-end TLS commissioning test, with a
Caddy example in the Compose and Kubernetes deployment examples, is
deferred to Phase 7.

### Suggested MQTT topics

``` text
kiosk/{device_id}/commands
kiosk/{device_id}/status
kiosk/{device_id}/heartbeat
kiosk/{device_id}/image/available
kiosk/{device_id}/metadata
kiosk/{device_id}/events
```

The server should retain the latest desired configuration and content
version. When a device reconnects after being offline, it should
retrieve the current state rather than needing to replay every missed
update.

## 8. Image delivery and HDMI display

### Image format

PNG is the selected image format. It is lossless and appropriate for
text, diagrams, graphics, and other content where sharp edges and exact
pixels matter.

PNG file size depends heavily on image content. Photographs and noisy
images may compress less effectively than flat-color graphics. The Zero
W's Wi-Fi throughput and CPU performance make this an important test
area.

### Suggested image update sequence

1.  Server publishes an image-available notification over MQTT.
2.  Notification identifies the image version, HTTPS URL, expected size,
    and SHA-256 checksum.
3.  Device downloads the PNG over HTTPS into RAM.
4.  Device validates file size and checksum.
5.  Device decodes the PNG (Go `image/png`).
6.  Device converts the decoded image into the display pixel format.
7.  Device renders into a back buffer.
8.  Display switches to the new buffer only after successful validation
    and decoding.
9.  Device reports the displayed image version to the server.

This avoids displaying partially downloaded or invalid images.

### Memory requirements

For a 1920×1080 image:

  Buffer format                  Approximate size
  ---------------------------- ------------------
  RGB565                                 3.96 MiB
  RGB888                                 5.93 MiB
  Two RGB565 display buffers             7.91 MiB

These sizes are manageable within 512 MB of RAM, although the OS and
application also require memory.

Use RAM for downloaded PNG files, decoded images, and display buffers.
Do not routinely write images to the SD card.

### Performance risk

The Raspberry Pi Zero W has only 2.4 GHz Wi-Fi. Large PNG files arriving
every few seconds may be a bottleneck. Measure actual image sizes,
download times, decode times, and display update latency on the target
hardware before finalizing the update interval.

## 9. Filesystem and persistent configuration

The system should minimize SD-card writes to reduce the risk of
filesystem corruption during unexpected power loss.

### Proposed storage layout

``` text
SD card
|
+-- p1 /boot/firmware (vfat)       Read-only in prod
|
+-- p2 / (ext4)                    Read-only, RAM overlay in prod
|   +-- Operating system
|   +-- Application binaries
|   +-- Libraries
|   +-- System configuration
|
+-- p3 /data (ext4, 64 MB)         Writable
    +-- device.json
    +-- identity/
    |   +-- device_uuid
    |   +-- device_token
    +-- nm-connections/            bind-mounted NM keyfiles
    +-- provisioning/
    |   +-- complete
    +-- ssh/                       host key, authorized_keys
    +-- admin/password-hash        optional, from the backend
    +-- timesync/                  timesyncd clock file
```

Built by `edge/image` (pi-gen); details in `edge/image/AGENTS.md`.

### Persistent data

Only data that must survive reboot should be written persistently:

-   Device UUID.
-   Kiosk name.
-   Management server URL and ports.
-   Wi-Fi credentials.
-   Device-specific authentication credentials.
-   Provisioning state.

Keep the Wi-Fi password in a NetworkManager connection profile rather
than duplicating it in the general device JSON file.

### Runtime data

Use RAM-backed storage for:

-   `/tmp`.
-   `/run`.
-   Logs where practical.
-   Downloaded PNG files.
-   Decoded image buffers.
-   Temporary configuration files.

### Power-loss protection

-   Keep root and boot read-only during normal operation.
-   Minimize writes to the configuration partition.
-   Use temporary files, flush them, and atomically rename them when
    updating configuration.
-   Preserve the previous working configuration until a replacement has
    been validated.
-   Do not claim absolute protection against SD-card hardware failure.

The read-only design greatly reduces ordinary filesystem corruption risk
but does not eliminate all storage failure modes.

## 10. Software components

  -----------------------------------------------------------------------
  Component               Suggested technology    Responsibility
  ----------------------- ----------------------- -----------------------
  Provisioning portal     Go                      Captive portal, form
                                                  handling, setup
                                                  workflow

  Wi-Fi management        NetworkManager          Access point and client
                                                  connections

  Device manager          Go                      Registration, MQTT,
                                                  commands, heartbeats

  Image manager           Go (`image/png`)        HTTPS downloads,
                                                  validation, PNG
                                                  decoding

  Display renderer        Go with DRM/KMS         HDMI output and buffer
                                                  switching

  Service management      systemd                 Startup ordering,
                                                  restart behavior,
                                                  service dependencies
  -----------------------------------------------------------------------

For the initial version, the device manager and image manager can be
combined into one Go process to reduce complexity. Keep the
provisioning portal separate.

Language (decided 2026-11-30): all edge code is Go, one language for
the portal, agent and renderer. Static binaries with `CGO_ENABLED=0`
(`GOARCH=arm GOARM=6`, runs on Zero W and Zero 2 W); cgo only with the
owner's approval, when there is no alternative. TLS uses Go's
`crypto/tls` with the OS trust store. PNG decoding uses `image/png`,
which decodes the whole image into memory and may be slower than the
libpng spike; both are accepted (512 MB RAM, ~313 MB free). Re-measure
decode time on hardware before fixing the update interval. DRM/KMS via
ioctls (`golang.org/x/sys/unix`), no libdrm.

The display renderer can also be separate if that makes failures easier
to isolate.

## 11. Management server responsibilities

The remote server is the authority for device assignment, configuration,
commands, and content.

Suggested server-side records:

  -----------------------------------------------------------------------
  Record                              Example fields
  ----------------------------------- -----------------------------------
  Device                              UUID, name, model, registration
                                      date, last seen

  Device configuration                Assigned content, update interval,
                                      display settings

  Device status                       Online state, software version,
                                      last error

  Content                             Image ID, version, dimensions,
                                      checksum, download URL

  Commands                            Restart, refresh, change
                                      configuration, force registration

  Pairing code                        Code hash, expiration,
                                      account/group association, use
                                      status
  -----------------------------------------------------------------------

Suggested REST endpoints:

  Endpoint                           Purpose
  ---------------------------------- --------------------------------
  `POST /api/v1/devices/register`    Pair and register a device
  `POST /api/v1/devices/heartbeat`   Device status
  `GET /api/v1/devices/config`       Retrieve current configuration
  `GET /api/v1/images/{id}`          Download image
  `POST /api/v1/devices/events`      Report errors and events

The exact API and message schemas remain to be designed.

## 12. Boot and operating-mode behavior

### Commissioning mode

1.  Start essential system services.
2.  Check whether provisioning is complete.
3.  If not, start the setup access point.
4.  Start the captive portal.
5.  Wait for valid configuration and server registration.
6.  Persist configuration and credentials.
7.  Stop the portal and access point.
8.  Transition to normal mode.

### Normal mode

1.  Mount persistent configuration.
2.  Load device identity and NetworkManager profile.
3.  Connect to configured Wi-Fi.
4.  Connect to the management server.
5.  Authenticate using device-specific credentials.
6.  Synchronize device configuration.
7.  Subscribe to MQTT topics.
8.  Start or initialize the display renderer.
9.  Display a placeholder or last available in-memory image until new
    content arrives.
10. Process image notifications, commands, metadata, and heartbeats.

Because images are not persisted, the device should request the latest
image after each boot.

### Recovery mode

-   While running, retry the saved Wi-Fi network indefinitely. No
    outage timer starts the portal.
-   At power-up, if the saved network cannot be joined within the boot
    join window, start the setup access point and portal. Keep looking
    for the saved network while in setup mode and rejoin it if it
    appears.
-   Do not enter Wi-Fi recovery merely because the management server is
    unavailable.
-   Preserve existing configuration until replacement settings have been
    validated.

## 13. Implementation phases

### Phase 1 --- Base OS image

-   Build Raspberry Pi OS Lite 32-bit image.
-   Configure HDMI at 1920×1080.
-   Remove unnecessary services.
-   Configure read-only root and boot.
-   Create persistent configuration storage.
-   Configure RAM-backed runtime directories.
-   Add systemd service structure.

**Milestone:** Device boots reliably into a minimal custom environment.

### Phase 2 --- Wi-Fi provisioning

-   Install and configure NetworkManager.
-   Implement setup access point.
-   Implement captive portal and Wi-Fi scanning.
-   Collect and persist Wi-Fi credentials.
-   Implement normal client mode.
-   Implement automatic recovery behavior.

**Milestone:** Device can be configured without SSH, keyboard, or manual
file editing.

### Phase 3 --- Device commissioning and registration

-   Generate UUID.
-   Collect kiosk name and management server URL.
-   Accept pairing code.
-   Implement server registration.
-   Receive and persist device-specific credentials.
-   Implement recommissioning: power cycle without a reachable saved
    network starts setup mode. A full wipe is reflashing the card.

**Milestone:** A newly provisioned device appears as a registered device
in the management system.

### Phase 4 --- Server communication

-   Connect to MQTT over TLS.
-   Implement heartbeat and status messages.
-   Implement command reception.
-   Implement metadata synchronization.
-   Implement reconnect and offline behavior.

**Milestone:** Server can monitor and send commands to a device.

### Phase 5 --- Image delivery and display

-   Implement HTTPS image download.
-   Add PNG validation and SHA-256 verification.
-   Add PNG decoding.
-   Implement HDMI display output.
-   Add double buffering or equivalent safe frame switching.
-   Report image version and display status.

**Milestone:** Server can update the displayed image remotely without
rebooting the device.

### Phase 6 --- Production hardening

-   Test power interruption during commissioning.
-   Test power interruption during configuration updates.
-   Test Wi-Fi loss and recovery.
-   Test management-server outages.
-   Test invalid and expired pairing codes.
-   Test large PNG transfers and decode times.
-   Test repeated power cycles with read-only root.
-   Test long-running operation and memory use.
-   Verify credentials are not exposed in logs.

**Milestone:** Production image can be flashed and deployed without
manual configuration.

## 14. Initial development milestone

Do not implement the entire system at once. The first target should be a
custom image that:

1.  Boots into the setup access point.
2.  Presents the captive portal.
3.  Collects kiosk name, Wi-Fi credentials, management server URL, and
    pairing code.
4.  Generates and saves a UUID.
5.  Connects to Wi-Fi.
6.  Registers with a test management server.
7.  Saves the issued credentials.
8.  Reboots into normal mode with a read-only root filesystem.

Once this commissioning workflow is reliable on the actual Zero W
hardware, add MQTT communication and PNG display functionality.

## 15. Open technical decisions and risks

The following details remain open and should be resolved during
implementation:

1.  **PNG throughput:** Measure representative PNG sizes and update
    intervals on the Zero W. Large files may make frequent updates
    impractical.
    Zero 2 W measured (Spikes 2+3): 130-200 ms from file to screen for
    typical captures, ~450 ms worst case. Still open: download time over
    Wi-Fi and the original Zero W's slower CPU.
2.  **Display interface:** Decided (2026-11-29, Spikes 2+3): DRM/KMS
    on `vc4`, two dumb buffers with page flips, XRGB8888. Not the fbdev
    emulation (16 bpp, no page flip).
3.  **Captive portal implementation:** Evaluate existing projects
    against current OS and Zero W compatibility, or implement a small
    custom portal.
4.  **Configuration partition:** Decided: third partition `/data`,
    ext4, 64 MB, `noatime`, atomic writes (temp file, fsync, rename).
    See section 9 and `edge/image/AGENTS.md`.
5.  **Device authentication:** Decided: revocable device tokens (no
    client certificates). Remaining: token renewal and the revocation
    procedure.
6.  **Pairing API:** Decided: Crockford base32 `XXXX-XXXX` (dash
    optional when typed), 15-30 minute expiry, single use, rate limited,
    bound to a group. See `protocol/rest.md`.
7.  **Recovery threshold:** Decided: none. Setup mode starts only at
    power-up when the saved network is unreachable (section 5). Open:
    the length of the boot join window.
8.  **Factory reset:** Decided: no dedicated reset mode or command.
    Power cycling without a reachable saved network gives
    recommissioning; reflashing the card is the full wipe. The
    per-device machine-id is generated on first startup when missing,
    and the owner may clear it by hand.
9.  **Application updates:** Decide whether updates will be delivered
    through a controlled image replacement process or a separate
    application-update mechanism.
10. **Clock and certificates:** Ensure the device has sufficiently
    accurate time before validating TLS certificates. A device without a
    battery-backed clock may need network time synchronization during
    startup. Certificates come from the reverse proxy (see
    "TLS termination"); devices use the OS trust store.

------------------------------------------------------------------------

## 15. Website management and persistent browser sessions

### Purpose

The management software is intended to connect to external websites and display their content on one or more kiosks. Some websites will require interactive setup, authentication, or ongoing configuration before the desired page can be displayed.

The management server therefore needs a browser-automation and session-management subsystem. This is a server-side responsibility; the Raspberry Pi remains a lightweight display appliance and does not store website credentials, cookies, or browser profiles.

### Recommended architecture

Add three server-side services or logical components:

| Component | Responsibility |
|---|---|
| Website manager | Create and configure website connections; manage login and interactive browser setup |
| Browser/session worker | Run an isolated browser profile for each website connection and retain its session data |
| Page capture/renderer | Navigate to the configured page, wait for it to render, capture the kiosk viewport, and produce a PNG |

A suitable implementation to evaluate is Chromium controlled by Playwright. Playwright supports persistent browser contexts using a dedicated user-data directory. This allows cookies and browser profile data to be retained between capture jobs and browser restarts. Session-scoped browser state, such as `sessionStorage`, may require separate handling and should not be assumed to persist automatically.

The browser workers should run on the management server or dedicated browser-worker hosts, not on the Zero W devices. Browser automation can consume substantial CPU and RAM, particularly when several websites are active at once. It should be isolated from the device-management API and MQTT broker so that a slow or crashed browser does not interrupt device communications.

### Website connection workflow

1. Administrator creates a website connection in the management interface and supplies its starting URL.
2. The server starts an isolated browser session for that connection.
3. The administrator interacts with the website through a remotely accessible browser view.
4. The administrator completes login, MFA or other supported authentication steps, and configures the desired page, filters, dashboards, or preferences.
5. The system saves the browser profile and the connection's target URL and capture settings.
6. The administrator tests a capture and confirms the result.
7. The website connection is assigned to one or more kiosks or kiosk groups.
8. The server periodically or on demand refreshes the page, captures it, and publishes a new content version to the assigned kiosks.

The browser interface should support direct interaction rather than relying entirely on scripted login flows. This is important because websites may change their login process, use MFA, display consent dialogs, or require user-specific configuration.

### Persistent session handling

Each website connection should have its own isolated browser profile. Do not share a browser profile or cookies between unrelated website connections or accounts.

Persist, securely:

- Browser cookies and profile data needed to maintain login state.
- Website-specific local storage and preferences.
- Configured start URL and target page.
- Viewport dimensions and capture settings.
- Refresh schedule and last successful capture information.

Treat browser profiles as sensitive credentials. Restrict filesystem access, encrypt persistent profile storage where practical, protect backups, and provide a way to revoke or delete a connection's session. Do not expose cookies, passwords, or authentication tokens to kiosks or ordinary application logs.

A retained browser profile does not guarantee that a website session will remain valid indefinitely. Websites may expire sessions, require reauthentication, change their UI, or invalidate stored credentials. The manager should detect login pages and authentication failures, mark the connection as needing attention, and allow an administrator to reopen the interactive browser session and sign in again.

MFA and other security challenges should be completed through the legitimate interactive login process. The system should not attempt to bypass website access controls or anti-bot protections.

### Capture and content-delivery workflow

The server-side browser should render the target page at the kiosk's intended viewport, normally 1920×1080. After the page reaches a configured ready condition, the capture service creates a PNG image.

The capture pipeline should support:

- A configured target URL for each website connection.
- A fixed viewport matching the kiosk resolution.
- A configurable wait condition or delay for dynamic page content.
- Optional page-specific preparation steps, such as selecting a dashboard or applying filters.
- Full-viewport capture as the default; full-page capture only where explicitly desired.
- PNG validation and SHA-256 checksum generation.
- Capture timestamps, content versions, and error reporting.
- Scheduled refreshes and administrator-triggered refreshes.

The resulting PNG follows the existing device delivery design: the server publishes an MQTT image-available notification, and the kiosk downloads the image over HTTPS, verifies it, and displays it using its RAM-based image buffers.

A single website connection can be assigned to multiple kiosks. The server can reuse one successful capture for all assigned kiosks rather than running a separate browser session for each device, unless different kiosk-specific views or credentials are required.

### Website connection data model

Add a website-connection record to the management server:

| Field | Purpose |
|---|---|
| Connection ID | Stable internal identifier |
| Display name | Administrator-friendly name |
| Starting URL | Initial website address |
| Target URL | Configured page to capture |
| Browser profile reference | Location or identifier for its isolated persistent profile |
| Authentication state | Ready, login required, error, or disabled |
| Capture settings | Viewport, readiness condition, refresh schedule |
| Last capture | Timestamp, version, checksum, status |
| Assignments | Kiosk IDs or kiosk-group IDs receiving the content |

Keep website connections separate from physical kiosk records. This allows one configured website to serve multiple devices and allows a kiosk to be reassigned without rebuilding the browser session.

### Important distinction: snapshots versus interactive kiosk pages

The current device architecture delivers PNG images. That means the kiosk displays a visual snapshot of the website; it does not run the website itself. Links, forms, scrolling, video playback, and other browser interactions are not interactive on the kiosk under this design.

The interactive browser is used by an administrator in the management interface to configure and authenticate the website. The kiosk receives the rendered result.

If end users must interact directly with the website on the kiosk—for example, click buttons, enter text, scroll, or operate a live web application—the architecture must change. Options include running a local browser on each kiosk or streaming a remotely hosted browser session to the kiosk. Those approaches have substantially different hardware, security, networking, and maintenance requirements and are not included in the current PNG-based plan.

## 16. Updated implementation phases

The original device implementation phases remain, with a new server-side website-management workstream. A practical sequence is:

### Server workstream A — Website connection management

- Add website-connection records and administrator controls.
- Integrate a managed Chromium/Playwright browser worker.
- Provide a secure interactive browser view for login and configuration.
- Persist and isolate browser profiles.
- Detect expired sessions and provide a reauthentication workflow.

**Milestone:** An administrator can create a website connection, log in interactively, configure a target page, and reopen it later with its session retained.

### Server workstream B — Capture and distribution

- Configure 1920×1080 browser viewport.
- Implement page readiness and capture settings.
- Capture PNG output and calculate checksums.
- Add scheduled and manual refresh.
- Assign website connections to one or more kiosks or groups.
- Publish content-available notifications and serve images over HTTPS.

**Milestone:** A configured website can be captured and displayed on one or more kiosks, with updates delivered when the page is refreshed.

The website-management and capture workstreams can be developed alongside the kiosk device work, but end-to-end testing requires the device registration and PNG display milestones to be operational.

## 17. Additional risks and open decisions

Add these items to the project risk register:

1. **Website compatibility:** Some websites may resist automation, require frequent MFA, use complex client-side rendering, or change their layout.
2. **Session expiration:** Browser profiles preserve session data but cannot guarantee that a website will keep a session valid. Reauthentication must be supported.
3. **Browser resource usage:** Chromium workers require considerably more memory and CPU than the kiosk agent. The management server may need separate browser-worker capacity and concurrency limits.
4. **Credential security:** Browser profiles contain sensitive authentication state. Access control, encryption, backup protection, and deletion procedures are required.
5. **Capture correctness:** Dynamic pages may need custom wait conditions or preparation steps to ensure the screenshot represents the intended state.
6. **Website terms and access controls:** Integrations must respect site permissions, terms, and authentication requirements; the system should not bypass anti-bot or access-control mechanisms.
7. **Content freshness:** Define per-connection refresh intervals, retry behavior, and what a kiosk should display when a new capture fails. Prefer retaining the last successfully delivered image on the server so a temporary capture failure does not blank the kiosk.
8. **Multiple kiosks:** Decide whether all assigned kiosks share the same capture or whether each requires a separate viewport, account, or website state.
9. **Interactive kiosk requirements:** Confirm that kiosks need only display snapshots. Direct user interaction with the website is outside the current PNG-based design.

---

## Summary

The selected architecture is a Raspberry Pi Zero W running a customized,
mostly read-only Raspberry Pi OS Lite image.

A first-boot captive portal commissions the device by collecting Wi-Fi
credentials, kiosk name, management server address, and a one-time
registration code. The device generates its own UUID, registers with the
server, and receives unique authentication credentials.

During normal operation, MQTT over TLS handles commands, metadata
notifications, heartbeats, and status. HTTPS delivers PNG images. The
device downloads and decodes images in RAM and updates its 1920×1080
HDMI display without writing image data to the SD card.

The first device implementation priority is a reliable commissioning and
registration workflow. In parallel, the server needs a website-management
workflow that can interactively configure and authenticate websites, retain
separate browser sessions, capture pages as PNG images, and assign those
captures to one or more kiosks. The current kiosk design displays snapshots;
direct interaction with websites on the kiosk would require a different
delivery architecture.
