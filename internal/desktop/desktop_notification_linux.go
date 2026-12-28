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
	dbusDaemonService       = "org.freedesktop.DBus"
	dbusDaemonPath          = dbus.ObjectPath("/org/freedesktop/DBus")
	maxTrackedNotifications = 64
)

// linuxNotificationClient sends clickable desktop notifications over
// org.freedesktop.Notifications (used by Kylin UKUI, GNOME, KDE, XFCE, etc.)
// and maps each notification ID back to its originating conversation so
// clicking a notification brings GoIM to that exact chat.
//
// Locking order: connectMu (serializes D-Bus setup/teardown) -> mu (short in-memory state lock).
// Close() cancels parentCtx without blocking on D-Bus network I/O.
type linuxNotificationClient struct {
	parentCtx    context.Context
	parentCancel context.CancelFunc

	connectMu sync.Mutex // serializes D-Bus setup/reconnect/reset; never held during Close()

	mu             sync.Mutex
	conn           *dbus.Conn
	owner          string
	actionsKnown   bool
	actionsOK      bool
	supportsMarkup bool
	closed         bool
	signals        chan *dbus.Signal
	watchCancel    context.CancelFunc

	byID        map[uint32]string
	order       []uint32
	closedEarly map[uint32]time.Time

	onActivate func(convID string)
}

type platformNotificationClient = linuxNotificationClient

func newPlatformNotificationClient(onActivate func(convID string)) *platformNotificationClient {
	if os.Getenv("VIVA_HEADLESS") == "1" {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &linuxNotificationClient{
		parentCtx:    ctx,
		parentCancel: cancel,
		byID:         make(map[uint32]string),
		closedEarly:  make(map[uint32]time.Time),
		onActivate:   onActivate,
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
	parentCancel := c.parentCancel
	watchCancel := c.watchCancel
	conn := c.conn
	sig := c.signals
	c.conn = nil
	c.signals = nil
	c.watchCancel = nil
	c.owner = ""
	c.actionsKnown = false
	c.actionsOK = false
	c.supportsMarkup = false
	clear(c.byID)
	clear(c.closedEarly)
	c.order = nil
	c.mu.Unlock()

	if parentCancel != nil {
		parentCancel()
	}
	if watchCancel != nil {
		watchCancel()
	}
	if conn != nil {
		if sig != nil {
			conn.RemoveSignal(sig)
		}
		_ = conn.Close()
	}
}

func (c *linuxNotificationClient) resetConnection() {
	c.mu.Lock()
	watchCancel := c.watchCancel
	conn := c.conn
	sig := c.signals
	c.conn = nil
	c.signals = nil
	c.watchCancel = nil
	c.owner = ""
	c.actionsKnown = false
	c.actionsOK = false
	c.supportsMarkup = false
	clear(c.byID)
	clear(c.closedEarly)
	c.order = nil
	c.mu.Unlock()

	if watchCancel != nil {
		watchCancel()
	}
	if conn != nil {
		if sig != nil {
			conn.RemoveSignal(sig)
		}
		_ = conn.Close()
	}
}

func (c *linuxNotificationClient) ensureConnected() (*dbus.Conn, string, bool, bool) {
	c.connectMu.Lock()
	defer c.connectMu.Unlock()

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, "", false, false
	}
	if c.conn != nil && c.conn.Connected() && c.actionsKnown {
		conn, owner, ok, markup := c.conn, c.owner, c.actionsOK, c.supportsMarkup
		c.mu.Unlock()
		return conn, owner, ok, markup
	}
	c.mu.Unlock()

	// Tear down any dead/stale connection cleanly before reconnecting.
	c.resetConnection()

	if c.parentCtx.Err() != nil {
		return nil, "", false, false
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, "", false, false
	}

	setup, finish := context.WithTimeout(c.parentCtx, 2*time.Second)
	defer finish()

	signals := make(chan *dbus.Signal, 32)
	conn.Signal(signals)

	// Watch NameOwnerChanged for org.freedesktop.Notifications so daemon
	// restarts, reloads, or idle-exits invalidate stale owners and ID maps.
	if err := conn.AddMatchSignalContext(setup,
		dbus.WithMatchSender(dbusDaemonService),
		dbus.WithMatchObjectPath(dbusDaemonPath),
		dbus.WithMatchInterface(dbusDaemonService),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, dbusNotifyService),
	); err != nil {
		conn.RemoveSignal(signals)
		_ = conn.Close()
		return nil, "", false, false
	}

	var caps []string
	if err := conn.Object(dbusNotifyService, dbusNotifyPath).CallWithContext(setup, dbusNotifyService+".GetCapabilities", 0).Store(&caps); err != nil {
		conn.RemoveSignal(signals)
		_ = conn.Close()
		return nil, "", false, false
	}
	actionsOK := slices.Contains(caps, "actions")
	supportsMarkup := slices.Contains(caps, "body-markup")

	var owner string
	if actionsOK {
		if err := conn.BusObject().CallWithContext(setup, dbusDaemonService+".GetNameOwner", 0, dbusNotifyService).Store(&owner); err != nil || owner == "" {
			conn.RemoveSignal(signals)
			_ = conn.Close()
			return nil, "", false, false
		}
		if err := conn.AddMatchSignalContext(setup,
			dbus.WithMatchSender(owner),
			dbus.WithMatchObjectPath(dbusNotifyPath),
			dbus.WithMatchInterface(dbusNotifyService),
		); err != nil {
			conn.RemoveSignal(signals)
			_ = conn.Close()
			return nil, "", false, false
		}
	}

	watchCtx, watchCancel := context.WithCancel(c.parentCtx)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		watchCancel()
		conn.RemoveSignal(signals)
		_ = conn.Close()
		return nil, "", false, false
	}
	c.conn = conn
	c.owner = owner
	c.actionsKnown = true
	c.actionsOK = actionsOK
	c.supportsMarkup = supportsMarkup
	c.signals = signals
	c.watchCancel = watchCancel
	c.mu.Unlock()

	go c.watchSignals(watchCtx, conn, owner, signals)
	return conn, owner, actionsOK, supportsMarkup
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
			if sig == nil {
				continue
			}
			if sig.Name == dbusDaemonService+".NameOwnerChanged" && sig.Path == dbusDaemonPath && len(sig.Body) >= 3 {
				if name, _ := sig.Body[0].(string); name == dbusNotifyService {
					newOwner, _ := sig.Body[2].(string)
					if newOwner != owner {
						go c.resetConnection()
						return
					}
				}
				continue
			}
			if owner == "" || sig.Sender != owner || sig.Path != dbusNotifyPath || len(sig.Body) < 1 {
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

func sanitizeDBusNotificationText(s string, escapeMarkup bool) string {
	if strings.IndexByte(s, 0) >= 0 {
		s = strings.ReplaceAll(s, "\x00", "")
	}
	if !escapeMarkup {
		return s
	}
	// Escape Pango/HTML markup characters so untrusted LAN messages never
	// inject markup or trigger Pango parse failures on UKUI/GNOME/KDE/Dunst.
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func (c *linuxNotificationClient) trackNotificationIDLocked(id uint32, convID string) {
	if id == 0 || convID == "" {
		return
	}
	// If NotificationClosed raced ahead of Notify returning (e.g. DND mode), skip tracking.
	if closedAt, early := c.closedEarly[id]; early {
		delete(c.closedEarly, id)
		if time.Since(closedAt) < 5*time.Second {
			return
		}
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
	if _, exists := c.byID[id]; exists {
		delete(c.byID, id)
		c.removeOrderLocked(id)
		return
	}
	if c.closedEarly != nil && id != 0 {
		now := time.Now()
		if len(c.closedEarly) >= maxTrackedNotifications {
			for k, ts := range c.closedEarly {
				if now.Sub(ts) >= 5*time.Second {
					delete(c.closedEarly, k)
				}
			}
		}
		if len(c.closedEarly) < maxTrackedNotifications {
			c.closedEarly[id] = now
		}
	}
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
	for attempt := 0; attempt < 2; attempt++ {
		conn, owner, actionsOK, supportsMarkup := c.ensureConnected()
		if conn == nil || !actionsOK || owner == "" {
			return false, nil
		}

		cleanTitle := sanitizeDBusNotificationText(title, false)
		cleanBody := sanitizeDBusNotificationText(body, supportsMarkup)

		actions := []string{"default", i18n.T("查看消息")}
		hints := map[string]dbus.Variant{
			"desktop-entry": dbus.MakeVariant("goim"),
			"category":      dbus.MakeVariant("im.received"),
		}
		if filepath.IsAbs(avatarPath) {
			if info, statErr := os.Stat(avatarPath); statErr == nil && !info.IsDir() {
				hints["image-path"] = dbus.MakeVariant((&url.URL{Scheme: "file", Path: avatarPath}).String())
			}
		}

		ctx, cancel := context.WithTimeout(c.parentCtx, 3*time.Second)
		var id uint32
		call := conn.Object(owner, dbusNotifyPath).CallWithContext(
			ctx,
			dbusNotifyService+".Notify",
			0,
			"GoIM",
			uint32(0),
			"goim",
			cleanTitle,
			cleanBody,
			actions,
			hints,
			int32(-1),
		)
		callErr := call.Store(&id)
		cancel()
		if callErr != nil {
			// Notification daemon may have restarted or changed unique owner; reset and retry once.
			c.resetConnection()
			if attempt == 0 && c.parentCtx.Err() == nil {
				continue
			}
			return false, callErr
		}

		c.mu.Lock()
		if !c.closed {
			c.trackNotificationIDLocked(id, convID)
		}
		c.mu.Unlock()
		return true, nil
	}
	return false, nil
}
