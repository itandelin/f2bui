package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"f2bui/internal/eventstore"
)

type ChannelType string

const (
	Email    ChannelType = "email"
	Webhook  ChannelType = "webhook"
	Telegram ChannelType = "telegram"

	RedactedSecret = "********"

	HighFrequencyJailBans   = "high_frequency_jail_bans"
	HighFrequencyIPActivity = "high_frequency_ip_activity"
	HighFrequencyCountry    = "high_frequency_country_activity"
	ServiceFailure          = "service_failure"
	AdministrativeOperation = "administrative_operation"
	LogReadFailure          = "log_read_failure"
	GeoIPExpiration         = "geoip_expiration"
	EventCollectionFailure  = "event_collection_failure"
)

type Channel struct {
	ID      string            `json:"id"`
	Type    ChannelType       `json:"type"`
	Name    string            `json:"name"`
	Enabled bool              `json:"enabled"`
	Config  map[string]string `json:"config"`
}

type Delivery struct {
	ChannelID   string      `json:"channelId"`
	ChannelType ChannelType `json:"channelType"`
	RuleID      string      `json:"ruleId,omitempty"`
	Result      string      `json:"result"`
	Message     string      `json:"message"`
	Error       string      `json:"error,omitempty"`
	Time        time.Time   `json:"time"`
}

type Rule struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Enabled     bool          `json:"enabled"`
	Category    string        `json:"category"`
	Threshold   int           `json:"threshold"`
	Window      time.Duration `json:"window"`
	ChannelIDs  []string      `json:"channelIds"`
	QuietPeriod time.Duration `json:"quietPeriod"`
	LastSentAt  time.Time     `json:"lastSentAt,omitempty"`
}

type EvaluationResult struct {
	Sent    int `json:"sent"`
	Skipped int `json:"skipped"`
}

type Sender interface {
	Send(context.Context, Channel, Delivery) error
}

type EventStore interface {
	RecordEvent(context.Context, eventstore.Event) error
	RecordAudit(context.Context, eventstore.AuditEntry) error
	QueryEvents(context.Context, eventstore.EventFilter) ([]eventstore.Event, error)
}

type Options struct {
	Path   string
	Events EventStore
	Sender Sender
}

type Manager struct {
	options Options
}

type storeState struct {
	Channels []Channel `json:"channels"`
	Rules    []Rule    `json:"rules"`
}

func NewManager(options Options) Manager {
	return Manager{options: options}
}

func (m Manager) CreateChannel(ctx context.Context, actor string, channel Channel) (Channel, error) {
	if channel.ID == "" {
		channel.ID = uuid.NewString()
	}
	if err := validateChannel(channel); err != nil {
		return Channel{}, err
	}
	state, err := m.load()
	if err != nil {
		return Channel{}, err
	}
	state.Channels = append(state.Channels, channel)
	if err := m.save(state); err != nil {
		return Channel{}, err
	}
	_ = m.audit(ctx, actor, "notification_channel.create", channel.ID)
	return channel, nil
}

func (m Manager) UpdateChannel(ctx context.Context, actor string, channel Channel) error {
	if err := validateChannel(channel); err != nil {
		return err
	}
	state, err := m.load()
	if err != nil {
		return err
	}
	for index := range state.Channels {
		if state.Channels[index].ID == channel.ID {
			state.Channels[index] = channel
			if err := m.save(state); err != nil {
				return err
			}
			return m.audit(ctx, actor, "notification_channel.update", channel.ID)
		}
	}
	return fmt.Errorf("notification channel not found")
}

func (m Manager) DeleteChannel(ctx context.Context, actor, id string) error {
	state, err := m.load()
	if err != nil {
		return err
	}
	filtered := state.Channels[:0]
	for _, channel := range state.Channels {
		if channel.ID != id {
			filtered = append(filtered, channel)
		}
	}
	state.Channels = filtered
	if err := m.save(state); err != nil {
		return err
	}
	return m.audit(ctx, actor, "notification_channel.delete", id)
}

func (m Manager) ListChannels(context.Context) ([]Channel, error) {
	state, err := m.load()
	if err != nil {
		return nil, err
	}
	channels := make([]Channel, 0, len(state.Channels))
	for _, channel := range state.Channels {
		channels = append(channels, redactChannel(channel))
	}
	return channels, nil
}

func (m Manager) TestSend(ctx context.Context, actor, id string) error {
	channel, err := m.channel(id)
	if err != nil {
		return err
	}
	if !channel.Enabled {
		return fmt.Errorf("notification channel is disabled")
	}
	delivery := Delivery{ChannelID: channel.ID, ChannelType: channel.Type, Result: "success", Message: "test notification", Time: time.Now().UTC()}
	if m.options.Sender != nil {
		if err := m.options.Sender.Send(ctx, channel, delivery); err != nil {
			delivery.Result = "failure"
			delivery.Error = err.Error()
			_ = m.recordDelivery(ctx, delivery)
			return err
		}
	}
	if err := m.recordDelivery(ctx, delivery); err != nil {
		return err
	}
	return m.audit(ctx, actor, "notification_channel.test_send", id)
}

func (m Manager) DeliveryHistory(ctx context.Context, limit int) ([]Delivery, error) {
	if m.options.Events == nil {
		return nil, nil
	}
	events, err := m.options.Events.QueryEvents(ctx, eventstore.EventFilter{Kind: eventstore.KindNotificationDelivery, Limit: limit})
	if err != nil {
		return nil, err
	}
	deliveries := make([]Delivery, 0, len(events))
	for _, event := range events {
		deliveries = append(deliveries, Delivery{ChannelID: event.Context["channelId"], ChannelType: ChannelType(event.Context["channelType"]), RuleID: event.Context["ruleId"], Result: event.Result, Message: event.Message, Error: event.Context["error"], Time: event.Time})
	}
	return deliveries, nil
}

func (m Manager) SaveRule(ctx context.Context, actor string, rule Rule) error {
	if rule.ID == "" {
		rule.ID = uuid.NewString()
	}
	if rule.Threshold <= 0 {
		rule.Threshold = 1
	}
	if rule.Window <= 0 {
		rule.Window = time.Hour
	}
	state, err := m.load()
	if err != nil {
		return err
	}
	updated := false
	for index := range state.Rules {
		if state.Rules[index].ID == rule.ID {
			state.Rules[index] = rule
			updated = true
		}
	}
	if !updated {
		state.Rules = append(state.Rules, rule)
	}
	if err := m.save(state); err != nil {
		return err
	}
	return m.audit(ctx, actor, "notification_rule.save", rule.ID)
}

func (m Manager) EvaluateRules(ctx context.Context, now time.Time) (EvaluationResult, error) {
	state, err := m.load()
	if err != nil {
		return EvaluationResult{}, err
	}
	var result EvaluationResult
	for ruleIndex, rule := range state.Rules {
		if !rule.Enabled {
			continue
		}
		if !rule.LastSentAt.IsZero() && rule.QuietPeriod > 0 && now.Sub(rule.LastSentAt) < rule.QuietPeriod {
			result.Skipped++
			continue
		}
		count, err := m.countRuleEvents(ctx, rule, now)
		if err != nil {
			return result, err
		}
		if count < rule.Threshold {
			continue
		}
		for _, channelID := range rule.ChannelIDs {
			channel, err := m.channelFromState(state, channelID)
			if err != nil || !channel.Enabled {
				continue
			}
			delivery := Delivery{ChannelID: channel.ID, ChannelType: channel.Type, RuleID: rule.ID, Result: "success", Message: rule.Name, Time: now.UTC()}
			if m.options.Sender != nil {
				if err := m.options.Sender.Send(ctx, channel, delivery); err != nil {
					delivery.Result = "failure"
					delivery.Error = err.Error()
				}
			}
			_ = m.recordDelivery(ctx, delivery)
			if delivery.Result == "success" {
				result.Sent++
			}
		}
		state.Rules[ruleIndex].LastSentAt = now.UTC()
	}
	return result, m.save(state)
}

func (m Manager) countRuleEvents(ctx context.Context, rule Rule, now time.Time) (int, error) {
	if m.options.Events == nil {
		return 0, nil
	}
	events, err := m.options.Events.QueryEvents(ctx, eventstore.EventFilter{Since: now.Add(-rule.Window), Until: now, Limit: 10000})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, event := range events {
		if eventMatchesCategory(event, rule.Category) {
			count++
		}
	}
	return count, nil
}

func eventMatchesCategory(event eventstore.Event, category string) bool {
	switch category {
	case HighFrequencyJailBans, HighFrequencyIPActivity:
		return event.Kind == eventstore.KindBan || strings.EqualFold(event.Action, "ban")
	case HighFrequencyCountry:
		return event.Context["country"] != ""
	case ServiceFailure:
		return event.Kind == eventstore.KindServiceState && event.Result == "failure"
	case AdministrativeOperation:
		return event.Kind == eventstore.KindAudit
	case LogReadFailure:
		return strings.Contains(event.Message, "log read failed")
	case GeoIPExpiration:
		return strings.Contains(event.Message, "GeoIP") && strings.Contains(event.Message, "expired")
	case EventCollectionFailure:
		return strings.Contains(event.Message, "event collection") && event.Result == "failure"
	default:
		return false
	}
}

func (m Manager) recordDelivery(ctx context.Context, delivery Delivery) error {
	if m.options.Events == nil {
		return nil
	}
	contextValues := map[string]string{"channelId": delivery.ChannelID, "channelType": string(delivery.ChannelType), "ruleId": delivery.RuleID}
	if delivery.Error != "" {
		contextValues["error"] = delivery.Error
	}
	return m.options.Events.RecordEvent(ctx, eventstore.Event{Kind: eventstore.KindNotificationDelivery, Time: delivery.Time, Result: delivery.Result, Message: delivery.Message, Context: contextValues})
}

func (m Manager) audit(ctx context.Context, actor, action, id string) error {
	if m.options.Events == nil {
		return nil
	}
	return m.options.Events.RecordAudit(ctx, eventstore.AuditEntry{Actor: actor, Action: action, Result: "success", Context: map[string]string{"id": id}})
}

func (m Manager) channel(id string) (Channel, error) {
	state, err := m.load()
	if err != nil {
		return Channel{}, err
	}
	return m.channelFromState(state, id)
}

func (m Manager) channelFromState(state storeState, id string) (Channel, error) {
	for _, channel := range state.Channels {
		if channel.ID == id {
			return channel, nil
		}
	}
	return Channel{}, fmt.Errorf("notification channel not found")
}

func (m Manager) load() (storeState, error) {
	content, err := os.ReadFile(m.options.Path)
	if os.IsNotExist(err) {
		return storeState{}, nil
	}
	if err != nil {
		return storeState{}, err
	}
	var state storeState
	if err := json.Unmarshal(content, &state); err != nil {
		return storeState{}, err
	}
	return state, nil
}

func (m Manager) save(state storeState) error {
	if err := os.MkdirAll(filepath.Dir(m.options.Path), 0o755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.options.Path, append(content, '\n'), 0o600)
}

func validateChannel(channel Channel) error {
	if channel.Type != Email && channel.Type != Webhook && channel.Type != Telegram {
		return fmt.Errorf("unsupported notification channel type")
	}
	if strings.TrimSpace(channel.Name) == "" {
		return fmt.Errorf("notification channel name is required")
	}
	return nil
}

func redactChannel(channel Channel) Channel {
	redacted := channel
	redacted.Config = map[string]string{}
	for key, value := range channel.Config {
		if isSecretKey(key) {
			redacted.Config[key] = RedactedSecret
		} else {
			redacted.Config[key] = value
		}
	}
	return redacted
}

func isSecretKey(key string) bool {
	key = strings.ToLower(key)
	return strings.Contains(key, "token") || strings.Contains(key, "password") || strings.Contains(key, "secret")
}
