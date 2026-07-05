package notifications

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"f2bui/internal/eventstore"
)

func TestChannelCRUDRedactsSecrets(t *testing.T) {
	store, err := eventstore.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := NewManager(Options{Path: filepath.Join(t.TempDir(), "channels.json"), Events: store, Sender: &fakeSender{}})

	channel, err := manager.CreateChannel(context.Background(), "admin", Channel{Type: Webhook, Name: "ops", Enabled: true, Config: map[string]string{"url": "https://example.test/hook", "token": "secret"}})
	if err != nil {
		t.Fatal(err)
	}
	channels, err := manager.ListChannels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) != 1 || channels[0].Config["token"] != RedactedSecret || channels[0].Config["url"] == RedactedSecret {
		t.Fatalf("secret redaction failed: %#v", channels)
	}
	channel.Enabled = false
	if err := manager.UpdateChannel(context.Background(), "admin", channel); err != nil {
		t.Fatal(err)
	}
	if err := manager.DeleteChannel(context.Background(), "admin", channel.ID); err != nil {
		t.Fatal(err)
	}
	channels, _ = manager.ListChannels(context.Background())
	if len(channels) != 0 {
		t.Fatalf("delete failed: %#v", channels)
	}
}

func TestTestSendRecordsDeliveryHistory(t *testing.T) {
	root := t.TempDir()
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sender := &fakeSender{}
	manager := NewManager(Options{Path: filepath.Join(root, "channels.json"), Events: store, Sender: sender})
	channel, err := manager.CreateChannel(context.Background(), "admin", Channel{Type: Email, Name: "ops", Enabled: true, Config: map[string]string{"to": "ops@example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.TestSend(context.Background(), "admin", channel.ID); err != nil {
		t.Fatal(err)
	}
	history, err := manager.DeliveryHistory(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || len(history) != 1 || history[0].Result != "success" {
		t.Fatalf("missing delivery history: sent=%#v history=%#v", sender.sent, history)
	}
}

func TestDisabledAndFailedChannelsRecordReadableFailures(t *testing.T) {
	root := t.TempDir()
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := NewManager(Options{Path: filepath.Join(root, "channels.json"), Events: store, Sender: &fakeSender{err: errors.New("webhook down")}})
	disabled, err := manager.CreateChannel(context.Background(), "admin", Channel{Type: Telegram, Name: "chat", Enabled: false, Config: map[string]string{"botToken": "secret"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.TestSend(context.Background(), "admin", disabled.ID); err == nil {
		t.Fatal("disabled channel should not send")
	}
	enabled, err := manager.CreateChannel(context.Background(), "admin", Channel{Type: Webhook, Name: "ops", Enabled: true, Config: map[string]string{"url": "https://example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.TestSend(context.Background(), "admin", enabled.ID); err == nil {
		t.Fatal("sender failure should be returned")
	}
	history, err := manager.DeliveryHistory(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Result != "failure" {
		t.Fatalf("failed delivery not recorded: %#v", history)
	}
}

func TestRulesEvaluateThresholdsQuietPeriodsAndAvoidAutomaticResponses(t *testing.T) {
	root := t.TempDir()
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sender := &fakeSender{}
	manager := NewManager(Options{Path: filepath.Join(root, "channels.json"), Events: store, Sender: sender})
	channel, err := manager.CreateChannel(context.Background(), "admin", Channel{Type: Webhook, Name: "ops", Enabled: true, Config: map[string]string{"url": "https://example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	rule := Rule{Name: "sshd spike", Enabled: true, Category: HighFrequencyJailBans, Threshold: 2, Window: time.Hour, ChannelIDs: []string{channel.ID}, QuietPeriod: time.Hour}
	if err := manager.SaveRule(context.Background(), "admin", rule); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for range 2 {
		if err := store.RecordEvent(context.Background(), eventstore.Event{Kind: eventstore.KindBan, Time: now.Add(-time.Minute), Jail: "sshd", IP: "192.0.2.10"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := manager.EvaluateRules(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.EvaluateRules(context.Background(), now.Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first.Sent != 1 || second.Sent != 0 || len(sender.sent) != 1 || sender.automaticResponses != 0 {
		t.Fatalf("unexpected rule evaluation first=%#v second=%#v sender=%#v", first, second, sender)
	}
}

type fakeSender struct {
	sent               []Delivery
	err                error
	automaticResponses int
}

func (f *fakeSender) Send(_ context.Context, channel Channel, delivery Delivery) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, Delivery{ChannelID: channel.ID, ChannelType: channel.Type, Result: delivery.Result, Message: delivery.Message})
	return nil
}
