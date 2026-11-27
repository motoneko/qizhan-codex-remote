package bridge

import (
	"context"
	"encoding/base64"
	webpush "github.com/SherClockHolmes/webpush-go"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func validSubscription(s webpush.Subscription) bool {
	u, e := url.Parse(s.Endpoint)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") || len(s.Endpoint) > 2048 {
		return false
	}
	h := strings.ToLower(u.Hostname())
	allowed := h == "fcm.googleapis.com" || h == "updates.push.services.mozilla.com" || h == "web.push.apple.com" || strings.HasSuffix(h, ".notify.windows.com")
	auth, e := base64.RawURLEncoding.DecodeString(s.Keys.Auth)
	if e != nil || len(auth) != 16 {
		return false
	}
	key, e := base64.RawURLEncoding.DecodeString(s.Keys.P256dh)
	return allowed && e == nil && len(key) == 65
}
func (r *Relay) subscribe(w http.ResponseWriter, req *http.Request) {
	var s webpush.Subscription
	if Decode(req, &s) != nil || !validSubscription(s) {
		Fail(w, 400, "推送订阅无效")
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.State.Subscriptions == nil {
		r.State.Subscriptions = map[string]webpush.Subscription{}
	}
	if len(r.State.Subscriptions) >= 10 {
		Fail(w, 409, "通知设备达到上限")
		return
	}
	key := Hash(s.Endpoint)
	old, existed := r.State.Subscriptions[key]
	r.State.Subscriptions[key] = s
	if r.save() != nil {
		if existed {
			r.State.Subscriptions[key] = old
		} else {
			delete(r.State.Subscriptions, key)
		}
		Fail(w, 500, "无法保存订阅")
		return
	}
	JSON(w, 200, map[string]bool{"ok": true})
}
func (r *Relay) push(event string) {
	if os.Getenv("QIZHAN_VAPID_PRIVATE") == "" {
		return
	}
	if r.limited("push", 12, 60) {
		return
	}
	r.mu.Lock()
	subs := map[string]webpush.Subscription{}
	for k, s := range r.State.Subscriptions {
		subs[k] = s
	}
	r.mu.Unlock()
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for key, s := range subs {
		if !validSubscription(s) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		resp, e := webpush.SendNotificationWithContext(ctx, Raw(map[string]string{"title": "栖站 Codex", "body": event}), &s, &webpush.Options{HTTPClient: client, Subscriber: r.origin, VAPIDPublicKey: os.Getenv("QIZHAN_VAPID_PUBLIC"), VAPIDPrivateKey: os.Getenv("QIZHAN_VAPID_PRIVATE"), TTL: 600, Topic: "qizhan-codex"})
		cancel()
		if e == nil {
			resp.Body.Close()
			if resp.StatusCode == 404 || resp.StatusCode == 410 {
				r.mu.Lock()
				delete(r.State.Subscriptions, key)
				r.save()
				r.mu.Unlock()
			}
		}
	}
}
