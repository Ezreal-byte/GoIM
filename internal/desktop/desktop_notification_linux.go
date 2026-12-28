//go:build linux

package desktop

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"goim/internal/i18n"
)

const (
	dbusNotifyService       = "org.freedesktop.Notifications"
	dbusNotifyPath          = dbus.ObjectPath("/org/freedesktop/Notifications")
	maxTrackedNotifications = 64
)

// linuxNotificationClient sends clickable desktop notifications over
// org.freedesktop.Notifications (used by Kylin UKUI, GNOME, KDE, XFCE, etc.)
// and maps each notification ID back to its originating conversation so
// clicking a notification brings GoIM to that exact chat.
type linuxNotificationClient struct {
	mu      sync.Mutex
	conn    *dbus.Conn
	owner   string
	hasCaps bool
	closed  bool
	signals chan *dbus.Signal
	cancel  context.CancelFunc

	byID  map[uint32]string
	order []uint32

	onActivate func(convID string)
}

type platformNotificationClient = linuxNotificationClient

func newPlatformNotificationClient(onActivate func(convID string)) *platformNotificationClient {
	if os.Getenv("VIVA_HEADLESS") == "1" {
		return nil
	}
	return &linuxNotificationClient{
		byID:       make(map[uint32]string),
		onActivate: onActivate,
	}
}

func (c *linuxNotificationClient) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	cancel := c.cancel
	conn := c.conn
	sig := c.signals
	c.conn = nil
	c.signals = nil
	c.cancel = nil
	clear(c.byID)
	c.order = nil
	c.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if conn != nil {
		if sig != nil {
			conn.RemoveSignal(sig)
		}
		_ = conn.Close()
	}
}

func (c *linuxNotificationClient) ensureConnectedLocked() bool {
	if c.closed {
		return false
	}
	if c.conn != nil && c.conn.Connected() {
		return c.hasCaps
	}
	if c.conn != nil {
		if c.signals != nil {
			c.conn.RemoveSignal(c.signals)
		}
		_ = c.conn.Close()
		c.conn = nil
		c.signals = nil
		c.hasCaps = false
	}

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	setup, finish := context.WithTimeout(context.Background(), 2*time.Second)
	defer finish()

	obj := conn.Object(dbusNotifyService, dbusNotifyPath)
	var caps []string
	if err := obj.CallWithContext(setup, dbusNotifyService+".GetCapabilities", 0).Store(&caps); err != nil {
		_ = conn.Close()
		return false
	}
	if !slices.Contains(caps, "actions") {
		_ = conn.Close()
		return false
	}
	var owner string
	if err := conn.BusObject().CallWithContext(setup, "org.freedesktop.DBus.GetNameOwner", 0, dbusNotifyService).Store(&owner); err != nil || owner == "" {
		_ = conn.Close()
		return false
	}
	signals := make(chan *dbus.Signal, 32)
	conn.Signal(signals)
	if err := conn.AddMatchSignalContext(setup,
		dbus.WithMatchSender(owner),
		dbus.WithMatchObjectPath(dbusNotifyPath),
		dbus.WithMatchInterface(dbusNotifyService),
	); err != nil {
		conn.RemoveSignal(signals)
		_ = conn.Close()
		return false
	}

	ctx, cancel := context.WithCancel(context.Background())
	c.conn = conn
	c.owner = owner
	c.hasCaps = true
	c.signals = signals
	c.cancel = cancel
	go c.watchSignals(ctx, conn, owner, signals)
	return true
}

func (c *linuxNotificationClient) watchSignals(ctx context.Context, conn *dbus.Conn, owner string, signals <-chan *dbus.Signal) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-conn.Context().Done():
			return
		case sig, ok := <-signals:
			if !ok {
				return
			}
			if sig == nil || sig.Sender != owner || sig.Path != dbusNotifyPath || len(sig.Body) < 1 {
				continue
			}
			id, ok := sig.Body[0].(uint32)
			if !ok {
				continue
			}
			switch sig.Name {
			case dbusNotifyService + ".ActionInvoked":
				action := ""
				if len(sig.Body) >= 2 {
					action, _ = sig.Body[1].(string)
				}
				if action != "default" && action != "open" {
					continue
				}
				convID, cb := c.consumeNotificationID(id)
				if convID != "" && cb != nil {
					cb(convID)
				}
			case dbusNotifyService + ".NotificationClosed":
				c.forgetNotificationID(id)
			}
		}
	}
}

func (c *linuxNotificationClient) trackNotificationIDLocked(id uint32, convID string) {
	if id == 0 || convID == "" {
		return
	}
	if _, exists := c.byID[id]; !exists {
		c.order = append(c.order, id)
	}
	c.byID[id] = convID
	for len(c.order) > maxTrackedNotifications {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.byID, old)
	}
}

func (c *linuxNotificationClient) consumeNotificationID(id uint32) (string, func(string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	convID := c.byID[id]
	delete(c.byID, id)
	c.removeOrderLocked(id)
	return convID, c.onActivate
}

func (c *linuxNotificationClient) forgetNotificationID(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.byID, id)
	c.removeOrderLocked(id)
}

func (c *linuxNotificationClient) removeOrderLocked(id uint32) {
	for i, existing := range c.order {
		if existing == id {
			c.order = append(c.order[:i], c.order[i+1:]...)
			return
		}
	}
}

// Send dispatches a clickable freedesktop notification bound to convID.
// Returns handled=false when D-Bus actions are unavailable so the caller
// transparently falls back to Viva's default app.SendNotification.
func (c *linuxNotificationClient) Send(title, body, convID, avatarPath string) (handled bool, err error) {
	if c == nil || strings.TrimSpace(convID) == "" {
		return false, nil
	}
	c.mu.Lock()
	if !c.ensureConnectedLocked() {
		c.mu.Unlock()
		return false, nil
	}
	conn := c.conn
	owner := c.owner
	c.mu.Unlock()

	icon := "goim"
	if filepath.IsAbs(avatarPath) {
		icon = (&url.URL{Scheme: "file", Path: avatarPath}).String()
	}
	// Standard freedesktop "default" action fires when clicking the notification body.
	actions := []string{"default", i18n.T("查看消息")}
	hints := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant("goim"),
		"category":      dbus.MakeVariant("im.received"),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var id uint32
	call := conn.Object(owner, dbusNotifyPath).CallWithContext(
		ctx,
		dbusNotifyService+".Notify",
		0,
		"GoIM",
		uint32(0),
		icon,
		title,
		body,
		actions,
		hints,
		int32(-1),
	)
	if err := call.Store(&id); err != nil {
		return false, err
	}

	c.mu.Lock()
	if !c.closed {
		c.trackNotificationIDLocked(id, convID)
	}
	c.mu.Unlock()
	return true, nil
}
