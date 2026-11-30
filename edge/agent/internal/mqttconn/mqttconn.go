// Package mqttconn adapts paho.mqtt.golang to the agent's Conn interface.
// Reconnects are driven by the agent (backoff with jitter), so paho's own
// auto-reconnect is off. TLS: crypto/tls with the OS trust store.
package mqttconn

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/eclipse/paho.mqtt.golang/packets"
)

// Broker is a parsed mqtt:// or mqtts:// URL.
type Broker struct {
	TLS  bool
	Host string
	Port int
}

// ParseURL accepts mqtts://host[:port] (default 8883) and mqtt://host[:port] (default 1883).
func ParseURL(s string) (Broker, error) {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return Broker{}, fmt.Errorf("unsupported broker URL %q", s)
	}
	b := Broker{Host: u.Hostname()}
	switch u.Scheme {
	case "mqtts":
		b.TLS, b.Port = true, 8883
	case "mqtt":
		b.Port = 1883
	default:
		return Broker{}, fmt.Errorf("unsupported broker URL %q", s)
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return Broker{}, fmt.Errorf("unsupported broker URL %q", s)
		}
		b.Port = n
	}
	if b.Host == "" {
		return Broker{}, fmt.Errorf("unsupported broker URL %q", s)
	}
	return b, nil
}

type Options struct {
	Broker    Broker
	ClientID  string
	Username  string
	Password  string // device token; never logged
	WillTopic string
	Will      []byte
}

type Message struct {
	Topic   string
	Payload []byte
}

type Conn struct {
	c    mqtt.Client
	msgs chan Message
	lost chan error
}

func New(o Options) *Conn {
	c := &Conn{msgs: make(chan Message, 64), lost: make(chan error, 1)}
	scheme := "tcp"
	if o.Broker.TLS {
		scheme = "ssl"
	}
	opts := mqtt.NewClientOptions().
		AddBroker(fmt.Sprintf("%s://%s:%d", scheme, o.Broker.Host, o.Broker.Port)).
		SetClientID(o.ClientID).
		SetUsername(o.Username).
		SetPassword(o.Password).
		SetProtocolVersion(4).  // MQTT 3.1.1
		SetCleanSession(false). // QoS 1 commands queue while briefly offline
		SetKeepAlive(60*time.Second).
		SetConnectTimeout(30*time.Second).
		SetWriteTimeout(30*time.Second).
		SetAutoReconnect(false).
		SetConnectRetry(false).
		SetBinaryWill(o.WillTopic, o.Will, 1, true).
		SetDefaultPublishHandler(func(_ mqtt.Client, m mqtt.Message) {
			c.msgs <- Message{Topic: m.Topic(), Payload: m.Payload()}
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			select {
			case c.lost <- err:
			default:
			}
		})
	if o.Broker.TLS {
		opts.SetTLSConfig(&tls.Config{ServerName: o.Broker.Host, MinVersion: tls.VersionTLS12})
	}
	c.c = mqtt.NewClient(opts)
	return c
}

func (c *Conn) Messages() <-chan Message { return c.msgs }
func (c *Conn) Lost() <-chan error       { return c.lost }

// Connect blocks until CONNACK or failure.
func (c *Conn) Connect(ctx context.Context) error {
	// Drop a stale loss notice from the previous session.
	select {
	case <-c.lost:
	default:
	}
	t := c.c.Connect()
	select {
	case <-t.Done():
		return describe(t.Error())
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Conn) Subscribe(topic string) error {
	t := c.c.Subscribe(topic, 1, nil)
	if !t.WaitTimeout(30 * time.Second) {
		return errors.New("subscribe timed out")
	}
	return t.Error()
}

// Ack completes when the broker acknowledged a QoS 1 publish.
type Ack interface{ Wait(time.Duration) bool }

type tokenAck struct{ t mqtt.Token }

func (a tokenAck) Wait(d time.Duration) bool { return a.t.WaitTimeout(d) && a.t.Error() == nil }

func (c *Conn) Publish(topic string, qos byte, retain bool, payload []byte) Ack {
	return tokenAck{c.c.Publish(topic, qos, retain, payload)}
}

func (c *Conn) Disconnect() { c.c.Disconnect(500) }

func describe(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, packets.ErrorRefusedBadUsernameOrPassword):
		return errors.New("broker refused: bad username or password (token revoked or replaced?)")
	case errors.Is(err, packets.ErrorRefusedNotAuthorised):
		return errors.New("broker refused: not authorized")
	}
	return err
}
