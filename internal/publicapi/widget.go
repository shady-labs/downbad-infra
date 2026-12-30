package publicapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
)

const widgetMaxAge = 30

var (
	widgetPath = regexp.MustCompile(`^/widget/([^/]*)/data$`)
	// WidgetID is the public widget identifier: 26 characters of lowercase base32.
	WidgetID = regexp.MustCompile(`^[a-z2-7]{26}$`)
)

// Widget is one published system stats widget. The storage layer fills every
// reading; prepare removes what the owner did not choose and stale readings.
// It deliberately has no host, address, server or workspace field.
type Widget struct {
	Name    string         `json:"name"`
	Range   string         `json:"range"`
	Metrics []string       `json:"metrics"`
	AnySite bool           `json:"anySite"`
	Origins []string       `json:"origins"`
	Current *WidgetReading `json:"current"`
	History WidgetHistory  `json:"history"`
	// Specs is null unless the owner turned it on.
	Specs *WidgetSpecs `json:"specs"`
}

// WidgetSpecs holds exactly the machine facts a widget may show. Memory and
// disk are total bytes. It must never grow a kernel, uptime, hostname,
// interface or service field.
type WidgetSpecs struct {
	OS     *string `json:"os"`
	Arch   *string `json:"arch"`
	Cores  *int64  `json:"cores"`
	Memory *int64  `json:"memory"`
	Disk   *int64  `json:"disk"`
}

type WidgetReading struct {
	Time   int64    `json:"time"`
	CPU    *float64 `json:"cpu"`
	Memory *float64 `json:"memory"`
	Disk   *float64 `json:"disk"`
	RX     *float64 `json:"rx"`
	TX     *float64 `json:"tx"`
}

type WidgetHistory struct {
	Until int64           `json:"until"`
	Width int64           `json:"width"`
	Slots int             `json:"slots"`
	Items []WidgetReading `json:"items"`
}

func (r *WidgetReading) keep(metrics []string) {
	if !slices.Contains(metrics, "cpu") {
		r.CPU = nil
	}
	if !slices.Contains(metrics, "memory") {
		r.Memory = nil
	}
	if !slices.Contains(metrics, "disk") {
		r.Disk = nil
	}
	if !slices.Contains(metrics, "network") {
		r.RX, r.TX = nil, nil
	}
}

// prepare applies the owner's metric choice and the server stale cutoff.
// A reading older than the cutoff is dropped, never carried forward.
func (w *Widget) prepare(now int64) {
	if w.Current != nil && now-w.Current.Time > staleGrace {
		w.Current = nil
	}
	if w.Current != nil {
		w.Current.keep(w.Metrics)
	}
	if w.Origins == nil {
		w.Origins = []string{}
	}
	if w.History.Items == nil {
		w.History.Items = []WidgetReading{}
	}
	for i := range w.History.Items {
		w.History.Items[i].keep(w.Metrics)
	}
}

// maxAge keeps a cached current reading from outliving its stale cutoff.
func (w *Widget) maxAge(now int64) int {
	if w.Current == nil {
		return widgetMaxAge
	}
	left := (w.Current.Time + staleGrace - now) / 1000
	return int(max(0, min(left, widgetMaxAge)))
}

func (h *handler) widget(w http.ResponseWriter, r *http.Request, id string) {
	// Reject a malformed ID before touching the database.
	if !WidgetID.MatchString(id) {
		h.respond(w, nil, ErrPageNotFound, "widget")
		return
	}
	now := h.now().UnixMilli()
	widget, err := h.store.PublicWidget(r.Context(), id, now)
	if err != nil {
		h.respond(w, nil, err, "widget")
		return
	}
	widget.prepare(now)
	body, err := json.Marshal(widget)
	if err != nil {
		h.respond(w, nil, err, "widget")
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Set("Cache-Control", "public, max-age="+strconv.Itoa(widget.maxAge(now)))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(body, '\n'))
}
