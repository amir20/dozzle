package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/analytics"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/types"
	"github.com/rs/zerolog/log"
)

// processLogEvents processes log events from the listener channel
func (m *Manager) processLogEvents() {
	for {
		select {
		case <-m.ctx.Done():
			return
		case logEvent := <-m.listener.LogChannel():
			if logEvent == nil {
				return
			}
			m.processLogEvent(logEvent)
		}
	}
}

// processLogEvent processes a single log event and sends notifications for matching subscriptions
func (m *Manager) processLogEvent(logEvent *container.LogEvent) {
	// Get container and host from log event's ContainerID
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	defer cancel()

	c, host, err := m.listener.FindContainerWithHost(ctx, logEvent.ContainerID, nil)
	if err != nil {
		log.Error().Err(err).Str("containerID", logEvent.ContainerID).Msg("Failed to find container")
		return
	}

	// Skip logs from Dozzle's own containers to avoid feedback loops
	if isDozzleContainer(c) {
		return
	}

	notificationContainer := FromContainerModel(c, host)
	notificationLog := FromLogEvent(*logEvent)

	m.subscriptions.Range(func(_ int, sub *Subscription) bool {
		// Skip disabled or non-log subscriptions
		if !sub.Enabled || !sub.IsLogAlert() {
			return true
		}

		// Check container filter
		if !sub.MatchesContainer(notificationContainer) {
			return true
		}

		// Check log filter
		if !sub.MatchesLog(notificationLog) {
			return true
		}

		// Cooldown is per rule and container, regardless of log content.
		if sub.IsEventCooldownActive(notificationContainer.ID) {
			return true
		}
		if sub.Cooldown > 0 {
			sub.SetEventCooldown(notificationContainer.ID)
		}

		// Update stats
		sub.AddTriggeredContainer(notificationContainer.ID)
		sub.TriggerCount.Add(1)
		now := time.Now()
		sub.LastTriggeredAt.Store(&now)

		log.Debug().Str("containerID", notificationContainer.ID).Interface("log", notificationLog.Message).Msg("Matched subscription")

		// The expression needed plain numbers. What is sent keeps
		// them, and the order of the keys, as logged.
		sent := notificationLog
		if fields, ok := logEvent.Message.(container.Fields[any]); ok {
			sent.Message = fields
		}

		// Create notification
		notification := types.Notification{
			ID:        fmt.Sprintf("%s-%d", c.ID, time.Now().UnixNano()),
			Type:      types.LogNotification,
			Detail:    formatLogMessage(sent.Message),
			Container: notificationContainer,
			Log:       &sent,
			Subscription: types.SubscriptionConfig{
				ID:                  sub.ID,
				Name:                sub.Name,
				Enabled:             sub.Enabled,
				DispatcherID:        sub.DispatcherID,
				LogExpression:       sub.LogExpression,
				ContainerExpression: sub.ContainerExpression,
				Immediate:           sub.Immediate,
				Cooldown:            sub.Cooldown,
			},
			Timestamp: time.Now(),
		}

		// Send to the subscription's dispatcher
		if d, ok := m.getDispatcher(sub.DispatcherID); ok {
			m.dispatch(d, notification, sub.DispatcherID)
		}
		return true
	})
}

// processStatEvents processes stat events from the stats listener channel
func (m *Manager) processStatEvents() {
	for {
		select {
		case <-m.ctx.Done():
			return
		case event, ok := <-m.statsListener.Channel():
			if !ok || event == nil {
				return
			}
			m.processStatEvent(event)
		}
	}
}

// CPUCores is the core count CPU load is measured against: the container's CPU limit, or the
// host's core count when the container has no limit, and never less than one.
func CPUCores(cpuLimit float64, hostCPUs int) float64 {
	cores := cpuLimit
	if cores <= 0 {
		cores = float64(hostCPUs)
	}
	if cores <= 0 {
		cores = 1
	}
	return cores
}

// NormalizeCPUPercent converts a per-core CPU percentage (100% = one full core) into overall
// load (0-100%), matching the UI.
func NormalizeCPUPercent(cpuPercent, cpuLimit float64, hostCPUs int) float64 {
	return cpuPercent / CPUCores(cpuLimit, hostCPUs)
}

// processStatEvent processes a single stat event and sends notifications for matching metric subscriptions
func (m *Manager) processStatEvent(event *ContainerStatEvent) {
	notificationStat := types.NotificationStat{
		CPUPercent:    NormalizeCPUPercent(event.Stat.CPUPercent, event.Container.CPULimit, event.Host.NCPU),
		MemoryPercent: event.Stat.MemoryPercent,
		MemoryUsage:   event.Stat.MemoryUsage,
		Mounts:        FromContainerMounts(event.Container),
	}

	notificationContainer := FromContainerModel(event.Container, event.Host)

	m.subscriptions.Range(func(_ int, sub *Subscription) bool {
		// Skip disabled or non-metric subscriptions
		if !sub.Enabled || !sub.IsMetricAlert() {
			return true
		}

		// Check container filter first
		if !sub.MatchesContainer(notificationContainer) {
			return true
		}

		// Evaluate metric expression and record in sample window
		matched := sub.MatchesMetric(notificationStat)
		if !sub.RecordMetricSample(event.Stat.ID, matched) {
			return true
		}

		// Check per-container cooldown
		if sub.IsMetricCooldownActive(event.Stat.ID) {
			return true
		}

		// Set cooldown and update stats
		sub.SetMetricCooldown(event.Stat.ID)
		sub.AddTriggeredContainer(event.Stat.ID)
		sub.TriggerCount.Add(1)
		now := time.Now()
		sub.LastTriggeredAt.Store(&now)

		log.Debug().
			Str("containerID", event.Stat.ID).
			Float64("cpu", notificationStat.CPUPercent).
			Float64("memory", notificationStat.MemoryPercent).
			Str("subscription", sub.Name).
			Msg("Metric alert triggered")

		notification := types.Notification{
			ID:        fmt.Sprintf("%s-metric-%d", event.Stat.ID, time.Now().UnixNano()),
			Type:      types.MetricNotification,
			Detail:    fmt.Sprintf("CPU: %.1f%%, Memory: %.1f%%", notificationStat.CPUPercent, notificationStat.MemoryPercent),
			Container: notificationContainer,
			Stat:      &notificationStat,
			Subscription: types.SubscriptionConfig{
				ID:                  sub.ID,
				Name:                sub.Name,
				Enabled:             sub.Enabled,
				DispatcherID:        sub.DispatcherID,
				MetricExpression:    sub.MetricExpression,
				ContainerExpression: sub.ContainerExpression,
				Immediate:           sub.Immediate,
				Cooldown:            sub.Cooldown,
				SampleWindow:        sub.SampleWindow,
			},
			Timestamp: time.Now(),
		}

		if d, ok := m.getDispatcher(sub.DispatcherID); ok {
			m.dispatch(d, notification, sub.DispatcherID)
		}
		return true
	})
}

// processDockerEvents processes Docker events from the event listener channel
func (m *Manager) processDockerEvents() {
	for {
		select {
		case <-m.ctx.Done():
			return
		case event, ok := <-m.eventListener.Channel():
			if !ok || event == nil {
				return
			}
			m.processDockerEvent(event)
		}
	}
}

// processDockerEvent processes a single Docker event and sends notifications for matching event subscriptions
func (m *Manager) processDockerEvent(event *ContainerEventEntry) {
	notificationContainer := FromContainerModel(event.Container, event.Host)
	notificationEvent := types.NotificationEvent{
		Name:       event.Event.Name,
		ActorID:    event.Event.ActorID,
		Attributes: event.Event.ActorAttributes,
		Timestamp:  event.Event.Time,
	}

	m.subscriptions.Range(func(_ int, sub *Subscription) bool {
		if !sub.Enabled || !sub.IsEventAlert() {
			return true
		}

		if !sub.MatchesContainer(notificationContainer) {
			return true
		}

		if !sub.MatchesEvent(notificationEvent) {
			return true
		}

		if sub.IsEventCooldownActive(event.Event.ActorID) {
			return true
		}

		if sub.Cooldown > 0 {
			sub.SetEventCooldown(event.Event.ActorID)
		}

		sub.AddTriggeredContainer(event.Event.ActorID)
		sub.TriggerCount.Add(1)
		now := time.Now()
		sub.LastTriggeredAt.Store(&now)

		log.Debug().
			Str("containerID", event.Event.ActorID).
			Str("event", event.Event.Name).
			Str("subscription", sub.Name).
			Msg("Event alert triggered")

		detail := fmt.Sprintf("Container event: %s", event.Event.Name)
		if exitCode, ok := event.Event.ActorAttributes["exitCode"]; ok && event.Event.Name == "die" {
			detail = fmt.Sprintf("Container event: %s (exit code %s)", event.Event.Name, describeExitCode(exitCode))
		}
		if event.Event.Name == UpdateEventName {
			detail = describeUpdate(event.Event.ActorAttributes)
		}
		if event.Event.Name == UpdateAvailableEventName {
			detail = describeUpdateAvailable(event.Event.ActorAttributes)
		}

		notification := types.Notification{
			ID:        fmt.Sprintf("%s-event-%d", event.Event.ActorID, time.Now().UnixNano()),
			Type:      types.EventNotification,
			Detail:    detail,
			Container: notificationContainer,
			Event:     &notificationEvent,
			Subscription: types.SubscriptionConfig{
				ID:                  sub.ID,
				Name:                sub.Name,
				Enabled:             sub.Enabled,
				DispatcherID:        sub.DispatcherID,
				EventExpression:     sub.EventExpression,
				ContainerExpression: sub.ContainerExpression,
				Immediate:           sub.Immediate,
				Cooldown:            sub.Cooldown,
			},
			Timestamp: time.Now(),
		}

		if d, ok := m.getDispatcher(sub.DispatcherID); ok {
			m.dispatch(d, notification, sub.DispatcherID)
		}
		return true
	})
}

// describeUpdate is the detail of an update event: which image, and whether
// the swap kept the new container or put the old one back.
func describeUpdate(attributes map[string]string) string {
	verb := "updated"
	if attributes["rolledBack"] == "true" {
		verb = "update rolled back"
	}
	detail := fmt.Sprintf("Container %s: %s", verb, attributes["image"])
	if from, to := shortDigest(attributes["fromDigest"]), shortDigest(attributes["toDigest"]); from != "" && to != "" {
		detail += fmt.Sprintf(" (%s → %s)", from, to)
	}
	return detail
}

// describeUpdateAvailable is the detail of an update_available event: the
// image, and the versions when both images declare one, the digests otherwise.
func describeUpdateAvailable(attributes map[string]string) string {
	detail := fmt.Sprintf("Update available: %s", attributes["image"])
	if from, to := attributes["currentVersion"], attributes["latestVersion"]; from != "" && to != "" {
		detail += fmt.Sprintf(" (%s → %s)", from, to)
	} else if from, to := shortDigest(attributes["currentDigest"]), shortDigest(attributes["latestDigest"]); from != "" && to != "" {
		detail += fmt.Sprintf(" (%s → %s)", from, to)
	}
	return detail
}

// shortDigest is the first 12 hex characters of a repo@sha256:... or
// sha256:... digest, or "" for none.
func shortDigest(digest string) string {
	_, hex, found := strings.Cut(digest, "sha256:")
	if !found {
		return ""
	}
	return hex[:min(12, len(hex))]
}

// signalExitCodes maps the 128+N exit codes a container gets when a signal kills
// it to that signal's name.
//
// A bare "exit code 137" is routinely misread as an out-of-memory kill, both by
// people and by Dozzle Cloud's triage model, which was shipping headlines like
// "exited with code 137 — likely OOM" for ordinary Watchtower update cycles.
// 137 is SIGKILL: it is what `docker stop`, a host reboot, a redeploy, or an
// image updater produces whenever a container does not exit on SIGTERM within
// the grace period. A genuine out-of-memory kill arrives as its own "oom" event,
// so naming the signal costs nothing and removes the ambiguity at the source.
//
// Only codes that mean the same signal everywhere Docker runs are listed; the
// rest are returned unchanged rather than risking a wrong name.
var signalExitCodes = map[string]string{
	"129": "SIGHUP",
	"130": "SIGINT",
	"131": "SIGQUIT",
	"134": "SIGABRT",
	"137": "SIGKILL",
	"139": "SIGSEGV",
	"143": "SIGTERM",
}

// describeExitCode annotates a container exit code with its signal name when it
// has one, and otherwise returns it unchanged.
func describeExitCode(exitCode string) string {
	if signal, ok := signalExitCodes[exitCode]; ok {
		return exitCode + ", " + signal
	}
	return exitCode
}

func formatLogMessage(message any) string {
	switch v := message.(type) {
	case string:
		return v
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(b)
	}
}

// dropWarnInterval bounds how often dropped notifications are reported.
const dropWarnInterval = 10 * time.Second

// dispatch sends a notification in the background, or drops it when every send slot
// is busy. Waiting for a slot parked one goroutine per match, so a noisy container
// in front of a slow webhook grew them without bound.
func (m *Manager) dispatch(d dispatcher.Dispatcher, notification types.Notification, id int) {
	if !m.sendSem.TryAcquire(1) {
		m.droppedSends.Add(1)
		now := time.Now().UnixNano()
		last := m.lastDropWarn.Load()
		if now-last >= int64(dropWarnInterval) && m.lastDropWarn.CompareAndSwap(last, now) {
			log.Warn().Int64("dropped", m.droppedSends.Swap(0)).Int("dispatcher", id).Msg("Notifications dropped: too many sends in flight")
		}
		return
	}
	go func() {
		defer m.sendSem.Release(1)
		m.sendNotification(d, notification, id)
	}()
}

// sendNotification sends a notification using the dispatcher
func (m *Manager) sendNotification(d dispatcher.Dispatcher, notification types.Notification, id int) {
	ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
	defer cancel()

	if err := d.Send(ctx, notification); err != nil {
		log.Error().Err(err).Int("subscription", id).Msg("Failed to send notification")
		return
	}
	analytics.Count("notify." + string(notification.Type))
}
