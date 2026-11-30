// Package agent is the device manager: MQTT session, heartbeats, commands,
// config sync. One goroutine owns all state; the MQTT connect and the reboot
// flush run in helpers that report back over channels.
//
// A server or broker outage only delays things. It never touches Wi-Fi or
// commissioning state; only an explicit reregister command does.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"reflect"
	"time"

	"lcdcr/edge/agent/internal/api"
	"lcdcr/edge/agent/internal/atomicfile"
	"lcdcr/edge/agent/internal/backoff"
	"lcdcr/edge/agent/internal/command"
	"lcdcr/edge/agent/internal/identity"
	"lcdcr/edge/agent/internal/mqttconn"
	"lcdcr/edge/agent/internal/sysinfo"
	"lcdcr/edge/agent/internal/uuid"
)

// Conn is the MQTT session (mqttconn.Conn in production).
type Conn interface {
	Connect(ctx context.Context) error // blocks until CONNACK or failure
	Subscribe(topic string) error      // QoS 1, waits for SUBACK
	Publish(topic string, qos byte, retain bool, payload []byte) mqttconn.Ack
	Disconnect()
	Messages() <-chan mqttconn.Message
	Lost() <-chan error
}

type Options struct {
	DataDir       string
	RebootCommand string        // run through /bin/sh for restart and reregister
	TimeWait      time.Duration // wait for NTP before the first TLS connection
	Version       string

	// Overridable for tests.
	NewConn        func(mqttconn.Options) Conn
	Reboot         func(ctx context.Context) error
	TimeSynced     func() bool
	Backoff        *backoff.Backoff
	FirstHeartbeat time.Duration
	RebootFlush    time.Duration
}

const outboxMax = 32

type Agent struct {
	o      Options
	log    *slog.Logger
	paths  identity.Paths
	id     *identity.Identity
	config identity.Config
	api    *api.Client
	conn   Conn

	connected bool
	seen      command.Seen
	outbox    []map[string]any
	hbEvery   time.Duration
	hbTimer   *time.Timer
	rebootReq chan []mqttconn.Ack
}

// Run returns nil on a clean stop (ctx cancelled) and an error if the device
// is not set up correctly; systemd restarts it either way.
func Run(ctx context.Context, o Options, log *slog.Logger) error {
	if o.NewConn == nil {
		o.NewConn = func(mo mqttconn.Options) Conn { return mqttconn.New(mo) }
	}
	if o.Reboot == nil {
		cmd := o.RebootCommand
		o.Reboot = func(ctx context.Context) error { return exec.CommandContext(ctx, "/bin/sh", "-c", cmd).Run() }
	}
	if o.TimeSynced == nil {
		o.TimeSynced = sysinfo.TimeSynced
	}
	if o.Backoff == nil {
		o.Backoff = backoff.Default()
	}
	if o.FirstHeartbeat == 0 {
		o.FirstHeartbeat = 5 * time.Second
	}
	if o.RebootFlush == 0 {
		o.RebootFlush = 5 * time.Second
	}

	a := &Agent{o: o, log: log, paths: identity.Paths{Dir: o.DataDir}, seen: command.Seen{Cap: 64}, rebootReq: make(chan []mqttconn.Ack, 1)}
	id, err := identity.Load(a.paths)
	if err != nil {
		return err
	}
	a.id = id
	broker, err := mqttconn.ParseURL(id.MQTTURL)
	if err != nil {
		return err
	}
	cfg, warn := identity.LoadApplied(a.paths, id)
	if warn != nil {
		log.Warn("applied config", "error", warn)
	}
	a.config = cfg
	a.hbEvery = heartbeatEvery(cfg)
	a.api = api.New(id.APIBaseURL, id.Token)
	log.Info("kiosk-agent starting", "version", o.Version, "device_uuid", id.UUID, "broker", id.MQTTURL, "config_version", cfg.Version())

	if broker.TLS || len(id.APIBaseURL) > 8 && id.APIBaseURL[:8] == "https://" {
		if !a.waitForTime(ctx) {
			return nil
		}
	}

	a.conn = o.NewConn(mqttconn.Options{
		Broker: broker, ClientID: id.MQTTClientID, Username: id.MQTTUsername, Password: id.Token,
		WillTopic: a.topic("status"), Will: a.statusPayload("offline"),
	})
	a.sendEvent(map[string]any{"type": "boot", "severity": "info", "message": "kiosk-agent " + o.Version + " started"})
	a.loop(ctx)
	a.shutdown()
	return nil
}

func heartbeatEvery(c identity.Config) time.Duration {
	if s := c.Int("heartbeat_interval_s"); s >= 15 {
		return time.Duration(s) * time.Second
	}
	return time.Minute
}

func (a *Agent) topic(sub string) string { return a.id.TopicPrefix + "/" + sub }

func (a *Agent) waitForTime(ctx context.Context) bool {
	if a.o.TimeSynced() || a.o.TimeWait <= 0 {
		return true
	}
	a.log.Info("waiting for time sync before TLS", "max", a.o.TimeWait)
	deadline := time.Now().Add(a.o.TimeWait)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(250 * time.Millisecond):
		}
		if a.o.TimeSynced() {
			a.log.Info("time synced")
			return true
		}
	}
	a.log.Warn("time not synced; connecting anyway (certificate checks may fail until it is)")
	return true
}

func (a *Agent) loop(ctx context.Context) {
	connDone := make(chan error, 1)
	connecting := false
	retry := time.NewTimer(0)
	a.hbTimer = time.NewTimer(a.o.FirstHeartbeat)
	rebootReady := make(chan struct{}, 1)

	for {
		select {
		case <-ctx.Done():
			return

		case <-retry.C:
			connecting = true
			go func() {
				err := a.conn.Connect(ctx)
				if err == nil {
					// Persistent session keeps subscriptions, but subscribe anyway.
					for _, sub := range []string{"commands", "image/available", "metadata"} {
						if err = a.conn.Subscribe(a.topic(sub)); err != nil {
							a.conn.Disconnect()
							break
						}
					}
				}
				connDone <- err
			}()

		case err := <-connDone:
			connecting = false
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				d := a.o.Backoff.Next()
				a.log.Warn("cannot connect to broker", "error", err, "retry_in", d.Round(time.Second))
				retry.Reset(d)
				continue
			}
			a.onConnected(ctx)

		case err := <-a.conn.Lost():
			if !a.connected {
				continue
			}
			a.connected = false
			d := a.o.Backoff.Next()
			a.log.Warn("MQTT connection lost", "error", err, "retry_in", d.Round(time.Second))
			if !connecting {
				retry.Reset(d)
			}

		case m := <-a.conn.Messages():
			a.onMessage(ctx, m)

		case <-a.hbTimer.C:
			a.heartbeat(ctx)
			a.hbTimer.Reset(a.hbEvery)

		case acks := <-a.rebootReq:
			// Give the acks a moment to reach the broker, off the main goroutine.
			go func() {
				deadline := time.Now().Add(a.o.RebootFlush)
				for _, ack := range acks {
					if ack != nil {
						ack.Wait(time.Until(deadline))
					}
				}
				rebootReady <- struct{}{}
			}()

		case <-rebootReady:
			a.log.Info("rebooting")
			if err := a.o.Reboot(ctx); err != nil {
				a.log.Error("reboot command failed", "error", err)
			}
		}
	}
}

func (a *Agent) onConnected(ctx context.Context) {
	a.connected = true
	a.o.Backoff.Reset()
	a.log.Info("MQTT connected")
	a.conn.Publish(a.topic("status"), 1, true, a.statusPayload("online"))
	a.flushOutbox()
	a.syncConfig(ctx, "connect") // catch up, per protocol/mqtt.md
}

func (a *Agent) onMessage(ctx context.Context, m mqttconn.Message) {
	switch m.Topic {
	case a.topic("commands"):
		a.handleCommand(ctx, m.Payload)
	case a.topic("metadata"):
		var md struct {
			ConfigVersion *int64 `json:"config_version"`
		}
		if json.Unmarshal(m.Payload, &md) != nil || md.ConfigVersion == nil {
			a.log.Warn("ignoring invalid metadata message")
			return
		}
		if *md.ConfigVersion > a.config.Version() {
			a.log.Info("new config available", "config_version", *md.ConfigVersion, "applied", a.config.Version())
			a.syncConfig(ctx, "metadata")
		}
	case a.topic("image/available"):
		a.log.Info("image notification received; image display is not built yet")
	}
}

func (a *Agent) syncConfig(ctx context.Context, reason string) bool {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := a.api.Config(ctx)
	if err != nil {
		a.log.Warn("config fetch failed", "reason", reason, "error", err)
		return false
	}
	c := identity.Config(r.Config)
	if !c.Valid() {
		a.log.Warn("config fetch returned an invalid config", "reason", reason)
		return false
	}
	// The server is authoritative: apply whatever differs, even a lower version (e.g. a rebuilt server).
	if !reflect.DeepEqual(map[string]any(c), map[string]any(a.config)) {
		a.applyConfig(c)
	}
	return true
}

func (a *Agent) applyConfig(c identity.Config) {
	if err := identity.SaveApplied(a.paths, c); err != nil {
		// Keep running on it in memory; it is fetched again on the next connect.
		a.log.Error("cannot save applied config", "error", err)
	}
	a.config = maps.Clone(c)
	if every := heartbeatEvery(c); every != a.hbEvery {
		a.hbEvery = every
		a.hbTimer.Reset(every)
	}
	a.log.Info("applied config", "config_version", c.Version())
	a.sendEvent(map[string]any{"type": "config_applied", "severity": "info", "config_version": c.Version()})
}

func (a *Agent) statusPayload(state string) []byte {
	b, _ := json.Marshal(map[string]any{"state": state, "since": now(), "software_version": a.o.Version})
	return b
}

func now() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func (a *Agent) heartbeatPayload() map[string]any {
	hb := map[string]any{
		"sent_at":          now(),
		"uptime_s":         sysinfo.UptimeSeconds(),
		"software_version": a.o.Version,
		"config_version":   a.config.Version(),
		"time_synced":      a.o.TimeSynced(),
	}
	if v, ok := sysinfo.MemAvailableKB(); ok {
		hb["mem_available_kb"] = v
	}
	if v, ok := sysinfo.CPUTempC(); ok {
		hb["cpu_temp_c"] = v
	}
	if v, ok := sysinfo.WiFiRSSI("wlan0"); ok {
		hb["wifi"] = map[string]any{"rssi_dbm": v}
	}
	return hb
}

func (a *Agent) heartbeat(ctx context.Context) {
	hb := a.heartbeatPayload()
	if a.connected {
		b, _ := json.Marshal(hb)
		a.conn.Publish(a.topic("heartbeat"), 0, false, b)
		return
	}
	// MQTT down: REST fallback, then deliver queued events the same way.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if a.api.Heartbeat(ctx, hb) != nil {
		return // offline; the reconnect loop logs
	}
	for len(a.outbox) > 0 {
		if a.api.Event(ctx, a.outbox[0]) != nil {
			return
		}
		a.outbox = a.outbox[1:]
	}
}

// sendEvent publishes over MQTT, or queues until a connection (MQTT or REST) is up.
func (a *Agent) sendEvent(ev map[string]any) mqttconn.Ack {
	ev["event_id"] = uuid.NewV4()
	ev["occurred_at"] = now()
	if m, ok := ev["message"].(string); ok && len(m) > 500 {
		ev["message"] = m[:500]
	}
	if a.connected {
		b, _ := json.Marshal(ev)
		return a.conn.Publish(a.topic("events"), 1, false, b)
	}
	if len(a.outbox) >= outboxMax {
		a.outbox = a.outbox[1:]
	}
	a.outbox = append(a.outbox, ev)
	return nil
}

func (a *Agent) flushOutbox() {
	for _, ev := range a.outbox {
		b, _ := json.Marshal(ev)
		a.conn.Publish(a.topic("events"), 1, false, b)
	}
	a.outbox = nil
}

func (a *Agent) ack(id, result, msg string) mqttconn.Ack {
	sev := "info"
	if result == "failed" || result == "rejected" {
		sev = "warning"
	}
	ev := map[string]any{"type": "command_ack", "severity": sev, "command_id": id, "command_result": result}
	if msg != "" {
		ev["message"] = msg
	}
	return a.sendEvent(ev)
}

func (a *Agent) handleCommand(ctx context.Context, payload []byte) {
	d := command.Evaluate(payload, time.Now())
	switch d.Kind {
	case command.Ignore:
		a.log.Info("ignoring command", "command_id", d.ID, "reason", d.Reason)
		return
	case command.Reject:
		if a.seen.Add(d.ID) {
			a.log.Warn("rejecting command", "command_id", d.ID, "reason", d.Reason)
			a.ack(d.ID, "rejected", d.Reason)
		}
		return
	}
	if !a.seen.Add(d.ID) {
		a.log.Info("ignoring command", "command_id", d.ID, "reason", "already handled")
		return
	}
	a.log.Info("command", "type", d.Type, "command_id", d.ID)
	switch d.Type {
	case command.Identify:
		a.ack(d.ID, "rejected", "identify needs the display renderer, which is not built yet")
	case command.Refresh:
		a.ack(d.ID, "accepted", "")
		// Phase 5 adds: re-fetch the latest image.
		if a.syncConfig(ctx, "refresh") {
			a.ack(d.ID, "completed", "")
		} else {
			a.ack(d.ID, "failed", "config fetch failed")
		}
	case command.Restart:
		a.requestReboot(a.ack(d.ID, "accepted", ""), a.ack(d.ID, "completed", "rebooting"))
	case command.Reregister:
		a.ack(d.ID, "accepted", "")
		// Keeps the device UUID and the Wi-Fi profile; the setup portal starts on the next boot.
		var err error
		for _, p := range []string{a.paths.Complete(), a.paths.Token(), a.paths.AppliedConfig()} {
			if e := atomicfile.Remove(p); e != nil && !errors.Is(e, os.ErrNotExist) {
				err = e
			}
		}
		if err != nil {
			a.log.Error("reregister failed", "error", err)
			a.ack(d.ID, "failed", "could not remove credentials")
			return
		}
		a.log.Warn("credentials removed by reregister command; rebooting into setup mode")
		a.requestReboot(a.ack(d.ID, "completed", "rebooting into setup mode"))
	}
}

// requestReboot reboots once the acks are delivered (or RebootFlush passes).
// Sent to the loop's own channel, so never block: one pending reboot is enough.
func (a *Agent) requestReboot(acks ...mqttconn.Ack) {
	select {
	case a.rebootReq <- acks:
	default:
	}
}

func (a *Agent) shutdown() {
	if a.connected {
		// A clean disconnect suppresses the last will, so say offline ourselves.
		a.conn.Publish(a.topic("status"), 1, true, a.statusPayload("offline")).Wait(2 * time.Second)
		a.conn.Disconnect()
	}
	a.log.Info("stopped")
}
