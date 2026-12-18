package main

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AlertmanagerPayload is the subset of the Alertmanager webhook body that alertmatter reads.
type AlertmanagerPayload struct {
	Receiver        string  `json:"receiver"`
	Status          string  `json:"status"`
	Alerts          []Alert `json:"alerts"`
	ExternalURL     string  `json:"externalURL"`
	GroupKey        string  `json:"groupKey"`
	TruncatedAlerts int     `json:"truncatedAlerts"`
}

type Alert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	StartsAt     string            `json:"startsAt"`
	EndsAt       string            `json:"endsAt"`
	GeneratorURL string            `json:"generatorURL"`
	Fingerprint  string            `json:"fingerprint"`
}

// MattermostMessage is the incoming-webhook body. Text is always empty but stays on the wire.
type MattermostMessage struct {
	Text        string       `json:"text"`
	Username    string       `json:"username"`
	IconEmoji   string       `json:"icon_emoji"`
	Attachments []Attachment `json:"attachments"`
	Channel     string       `json:"channel"`
}

type Attachment struct {
	Fallback  string  `json:"fallback,omitempty"`
	Color     string  `json:"color"`
	Title     string  `json:"title,omitempty"`
	TitleLink string  `json:"title_link,omitempty"`
	Text      string  `json:"text,omitempty"`
	Fields    []Field `json:"fields,omitempty"`
	Footer    string  `json:"footer,omitempty"`
}

type Field struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

func buildMessage(payload AlertmanagerPayload, channel string, now time.Time) MattermostMessage {
	attachments := make([]Attachment, 0, len(payload.Alerts))
	for _, alert := range payload.Alerts {
		attachments = append(attachments, formatAttachment(alert, payload.ExternalURL, payload.Receiver, now))
	}
	return MattermostMessage{
		Attachments: attachments,
		Username:    "alertmatter",
		IconEmoji:   ":bell:",
		Channel:     channel,
	}
}

type level struct{ color, emoji string }

var (
	levelCritical = level{color: "#D93025", emoji: "🔴"}
	levelWarning  = level{color: "#F29900", emoji: "🟠"}
	levelInfo     = level{color: "#1A73E8", emoji: "🔵"}
	levelResolved = level{color: "#188038", emoji: "🟢"}
)

func isResolved(status string) bool {
	return strings.EqualFold(strings.TrimSpace(status), "resolved")
}

// alertLevel treats unknown severities as critical, so nothing renders quieter than it is.
func alertLevel(status, severity string) level {
	if isResolved(status) {
		return levelResolved
	}
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "warning", "warn":
		return levelWarning
	case "info", "informational":
		return levelInfo
	default:
		return levelCritical
	}
}

var (
	longDecimalRe = regexp.MustCompile(`-?\d+\.\d{3,}`)
	urlRe         = regexp.MustCompile(`https?://\S+`)
)

func isAllowedNumberPrefix(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '(', ':', '=', ',', '[', '<', '>':
		return true
	default:
		return false
	}
}

func isAllowedNumberSuffix(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', ')', ',', ';', ':', '%', ']':
		return true
	default:
		return false
	}
}

// roundNumbersInText rounds standalone decimals with 3+ fractional places while
// leaving IPv4 addresses, version strings, hostnames, and URL paths untouched.
func roundNumbersInText(text string) string {
	matches := longDecimalRe.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return text
	}
	urls := urlRe.FindAllStringIndex(text, -1)
	inURL := func(i int) bool {
		for _, u := range urls {
			if i >= u[0] && i < u[1] {
				return true
			}
		}
		return false
	}

	var b strings.Builder
	b.Grow(len(text))
	last := 0

	for _, m := range matches {
		start, end := m[0], m[1]
		if inURL(start) {
			continue
		}
		if start > 0 && !isAllowedNumberPrefix(text[start-1]) {
			continue
		}
		if end < len(text) && !isAllowedNumberSuffix(text[end]) {
			continue
		}

		v, err := strconv.ParseFloat(text[start:end], 64)
		if err != nil {
			continue
		}

		var formatted string
		if math.Abs(v) >= 0.01 || v == 0 {
			formatted = fmt.Sprintf("%.2f", v)
		} else {
			formatted = strconv.FormatFloat(v, 'g', 4, 64)
		}

		b.WriteString(text[last:start])
		b.WriteString(formatted)
		last = end
	}

	b.WriteString(text[last:])
	return b.String()
}

// formatCompactDuration formats a duration into at most two compact non-zero units.
func formatCompactDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Second {
		return "<1s"
	}
	if d >= 5*time.Minute {
		d = d.Truncate(time.Minute)
	} else {
		d = d.Truncate(time.Second)
	}

	days := d / (24 * time.Hour)
	d %= 24 * time.Hour
	hours := d / time.Hour
	d %= time.Hour
	minutes := d / time.Minute
	d %= time.Minute
	seconds := d / time.Second

	parts := make([]string, 0, 2)
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours > 0 && len(parts) < 2 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if minutes > 0 && len(parts) < 2 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	if seconds > 0 && len(parts) < 2 {
		parts = append(parts, fmt.Sprintf("%ds", seconds))
	}
	return strings.Join(parts, " ")
}

func parseAlertTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}

	t, err := time.Parse(time.RFC3339, raw)
	if err != nil || t.Year() <= 1 {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// formatTimingField returns the timing field title and value for an alert.
func formatTimingField(alert Alert, now time.Time) (string, string) {
	startsAt, ok := parseAlertTime(alert.StartsAt)
	if !ok {
		return "", ""
	}

	if isResolved(alert.Status) {
		if endsAt, endsOk := parseAlertTime(alert.EndsAt); endsOk && !endsAt.Before(startsAt) {
			dur := formatCompactDuration(endsAt.Sub(startsAt))
			if startsAt.Format("2006-01-02") == endsAt.Format("2006-01-02") {
				return "Duration", fmt.Sprintf("%s (%s → %s UTC)", dur, startsAt.Format("15:04"), endsAt.Format("15:04"))
			}
			return "Duration", fmt.Sprintf("%s (%s → %s)", dur, startsAt.Format("2006-01-02 15:04 UTC"), endsAt.Format("2006-01-02 15:04 UTC"))
		}
	}

	elapsed := now.UTC().Sub(startsAt)
	rel := "just now"
	if elapsed >= time.Second {
		rel = formatCompactDuration(elapsed) + " ago"
	}
	return "Started", fmt.Sprintf("%s (%s)", startsAt.Format("2006-01-02 15:04 UTC"), rel)
}

func firstNonEmpty(maps []map[string]string, keys ...string) string {
	for _, k := range keys {
		for _, m := range maps {
			if v := strings.TrimSpace(m[k]); v != "" {
				return v
			}
		}
	}
	return ""
}

// selectKeyFields extracts 3-4 deduplicated, high-signal fields and omits noisy EC2/infra labels.
func selectKeyFields(alert Alert, now time.Time) []Field {
	labelFirst := []map[string]string{alert.Labels, alert.Annotations}
	labelsOnly := []map[string]string{alert.Labels}

	var fields []Field

	host := firstNonEmpty(labelFirst, "hostname", "instance_name")
	if host == "" {
		host = firstNonEmpty(labelsOnly, "instance")
	}
	if name := alert.Labels["instance_name"]; name != "" && name != host {
		host = fmt.Sprintf("%s (%s)", name, host)
	}
	if group := alert.Labels["group"]; group != "" {
		host = fmt.Sprintf("%s · %s", host, group)
	}
	if host != "" {
		fields = append(fields, Field{Title: "Host", Value: host, Short: true})
	}

	service := firstNonEmpty(labelFirst, "service")
	if service == "" {
		service = firstNonEmpty(labelsOnly, "job")
	}
	if service != "" {
		fields = append(fields, Field{Title: "Service", Value: service, Short: true})
	}

	if title, val := selectContextField(labelFirst, host); val != "" {
		fields = append(fields, Field{Title: title, Value: val, Short: true})
	}

	if title, val := formatTimingField(alert, now); val != "" {
		fields = append(fields, Field{Title: title, Value: val, Short: true})
	}

	return fields
}

func selectContextField(maps []map[string]string, host string) (string, string) {
	mountpoint := firstNonEmpty(maps, "mountpoint")
	device := firstNonEmpty(maps, "device")
	switch {
	case mountpoint != "" && device != "":
		return "Disk", fmt.Sprintf("%s (%s)", mountpoint, device)
	case mountpoint != "":
		return "Disk", mountpoint
	case device != "":
		return "Disk", device
	}

	candidates := []struct {
		title string
		keys  []string
	}{
		{title: "Cluster", keys: []string{"cluster"}},
		{title: "Namespace", keys: []string{"namespace"}},
		{title: "Database", keys: []string{"db", "database"}},
		{title: "Redis", keys: []string{"redis_instance"}},
		{title: "Stream", keys: []string{"stream"}},
		{title: "Consumer", keys: []string{"consumer"}},
		{title: "Silo", keys: []string{"silo"}},
		{title: "Server", keys: []string{"server"}},
		{title: "Target", keys: []string{"url", "endpoint"}},
	}

	for _, c := range candidates {
		if val := firstNonEmpty(maps, c.keys...); val != "" && val != host {
			return c.title, val
		}
	}
	return "", ""
}

// buildLinks builds deduplicated Markdown links to Dashboard, Grafana, Alertmanager, and Runbook.
func buildLinks(alert Alert, dashboard, externalURL string) string {
	var links []string
	if dashboard != "" {
		links = append(links, fmt.Sprintf("[Dashboard](%s)", dashboard))
	}

	genURL := strings.TrimSpace(alert.GeneratorURL)
	if genURL != "" && genURL != dashboard {
		label := "Source"
		if strings.Contains(strings.ToLower(genURL), "grafana") {
			label = "Grafana"
		}
		links = append(links, fmt.Sprintf("[%s](%s)", label, genURL))
	}

	if base := strings.TrimRight(strings.TrimSpace(externalURL), "/"); base != "" {
		amURL := base
		if alertname := strings.TrimSpace(alert.Labels["alertname"]); alertname != "" {
			filter := url.QueryEscape(fmt.Sprintf("{alertname=%q}", alertname))
			amURL = fmt.Sprintf("%s/#/alerts?filter=%s", base, filter)
		}
		links = append(links, fmt.Sprintf("[Alertmanager](%s)", amURL))
	}

	runbook := firstNonEmpty([]map[string]string{alert.Annotations}, "runbook", "runbook_url")
	if runbook != "" {
		links = append(links, fmt.Sprintf("[Runbook](%s)", runbook))
	}

	return strings.Join(links, " · ")
}

func formatAlertTitle(alert Alert) string {
	severity := strings.ToUpper(strings.TrimSpace(alert.Labels["severity"]))
	alertname := strings.TrimSpace(alert.Labels["alertname"])
	if alertname == "" {
		alertname = "Alert"
	}
	summary := strings.TrimSpace(alert.Annotations["summary"])

	badge := "[FIRING]"
	if isResolved(alert.Status) {
		badge = "[RESOLVED]"
	} else if severity != "" {
		badge = fmt.Sprintf("[FIRING · %s]", severity)
	}

	title := fmt.Sprintf("%s %s %s", alertLevel(alert.Status, severity).emoji, badge, alertname)
	if summary != "" && !strings.EqualFold(summary, alertname) {
		title += " — " + summary
	}
	return title
}

func formatAlertFooter(alert Alert, receiver string) string {
	var parts []string
	if r := strings.TrimSpace(receiver); r != "" {
		parts = append(parts, "Receiver: "+r)
	}
	if fp := strings.TrimSpace(alert.Fingerprint); fp != "" {
		if len(fp) > 8 {
			fp = fp[:8]
		}
		parts = append(parts, "Fingerprint: "+fp)
	}
	return strings.Join(parts, " · ")
}

// formatAttachment formats one Alertmanager alert into a compact Mattermost attachment.
func formatAttachment(alert Alert, externalURL, receiver string, now time.Time) Attachment {
	title := formatAlertTitle(alert)
	dashboard := firstNonEmpty([]map[string]string{alert.Annotations}, "dashboard", "dashboard_url")
	titleLink := dashboard
	if titleLink == "" {
		titleLink = strings.TrimSpace(alert.GeneratorURL)
	}
	if titleLink == "" {
		titleLink = strings.TrimRight(strings.TrimSpace(externalURL), "/")
	}

	var bodyParts []string
	if desc := strings.TrimSpace(alert.Annotations["description"]); desc != "" {
		bodyParts = append(bodyParts, roundNumbersInText(desc))
	}
	if links := buildLinks(alert, dashboard, externalURL); links != "" {
		bodyParts = append(bodyParts, links)
	}

	fields := selectKeyFields(alert, now)

	fallback := title
	if len(fields) > 0 && fields[0].Title == "Host" {
		fallback = fmt.Sprintf("%s (%s)", title, fields[0].Value)
	}

	return Attachment{
		Fallback:  fallback,
		Color:     alertLevel(alert.Status, alert.Labels["severity"]).color,
		Title:     title,
		TitleLink: titleLink,
		Text:      strings.Join(bodyParts, "\n\n"),
		Fields:    fields,
		Footer:    formatAlertFooter(alert, receiver),
	}
}
