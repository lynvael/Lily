package ui_test

import (
	"context"
	"sync"

	"github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceapp "github.com/lynvael/Lily/internal/voice/app"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type recorded struct {
	name string
	data any
}

type emitter struct {
	mu     sync.Mutex
	events []recorded
}

func (e *emitter) Emit(name string, data any) {
	e.mu.Lock()
	e.events = append(e.events, recorded{name, data})
	e.mu.Unlock()
}

func (e *emitter) snapshot() []recorded {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]recorded(nil), e.events...)
}

type panicOnceEmitter struct {
	mu     sync.Mutex
	events []recorded
	panics int
}

func (f *panicOnceEmitter) Emit(name string, data any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, recorded{name, data})
	if f.panics == 0 {
		f.panics++
		panic("emitter failed")
	}
}

func (f *panicOnceEmitter) snapshot() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.events...)
}

func eventNames(events []recorded) []string {
	out := make([]string, len(events))
	for i, ev := range events {
		out[i] = ev.name
	}
	return out
}

type fakeCosts struct {
	mu       sync.Mutex
	costs    map[string]usagedomain.MessageCost
	err      error
	requests [][]string
}

func (f *fakeCosts) MessageCosts(
	_ context.Context,
	messageIDs []string,
) (map[string]usagedomain.MessageCost, error) {
	f.mu.Lock()
	f.requests = append(f.requests, append([]string(nil), messageIDs...))
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.costs, nil
}

func (f *fakeCosts) requestedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, 0)
	for _, call := range f.requests {
		out = append(out, call...)
	}
	return out
}

type fakeChatBackend struct {
	sentText     string
	replyID      domain.MessageID
	sendErr      error
	page         convports.HistoryPage
	historyErr   error
	historyQuery convports.HistoryPageQuery
	cancelled    domain.MessageID
	cancelErr    error
	latest       *domain.ReplyStats
	latestErr    error
}

func (b *fakeChatBackend) SendMessage(_ context.Context, text string) (domain.MessageID, error) {
	b.sentText = text
	return b.replyID, b.sendErr
}
func (b *fakeChatBackend) GetHistory(
	_ context.Context,
	q convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	b.historyQuery = q
	return b.page, b.historyErr
}
func (b *fakeChatBackend) CancelReply(_ context.Context, id domain.MessageID) error {
	b.cancelled = id
	return b.cancelErr
}
func (b *fakeChatBackend) LatestAssistantStats(context.Context) (*domain.ReplyStats, error) {
	return b.latest, b.latestErr
}

type fakeUsageBackend struct {
	summary      usageapp.GlobalSummary
	summaryErr   error
	summaryCalls int
	details      usageapp.MessageUsageDetails
	detailsErr   error
	ids          []string
	allIDs       [][]string
	detailCalls  int
}

func (f *fakeUsageBackend) GlobalSummary(context.Context) (usageapp.GlobalSummary, error) {
	f.summaryCalls++
	return f.summary, f.summaryErr
}

func (f *fakeUsageBackend) MessageUsageDetails(
	_ context.Context,
	ids []string,
) (usageapp.MessageUsageDetails, error) {
	f.detailCalls++
	f.ids = append([]string(nil), ids...)
	f.allIDs = append(f.allIDs, append([]string(nil), ids...))
	return f.details, f.detailsErr
}

type fakeHistoryReader struct {
	page  convports.HistoryPage
	err   error
	query convports.HistoryPageQuery
	calls int
}

func (f *fakeHistoryReader) GetHistory(
	_ context.Context,
	q convports.HistoryPageQuery,
) (convports.HistoryPage, error) {
	f.calls++
	f.query = q
	return f.page, f.err
}

type fakeVoiceBackend struct {
	draft          voiceapp.VoiceDraftEvent
	dismissErr     error
	draftDismissed bool
	status         voiceapp.VoiceStatus
	intentResult   bool
	intentErr      error
	intentCalls    int
	lastSequence   int64
	lastEnabled    bool
	seq            int64
	enabled        bool
	volume         float64
	volumeCalls    int
	devices        voiceports.AudioDevices
	devicesErr     error
	devicesCalls   int
	monitorID      string
	startErr       error
	startCalls     int
	stopErr        error
	stopCalls      int
	stopped        string
	playbackErr    error
	playbackCalls  int
}

func (b *fakeVoiceBackend) SetMicIntent(
	_ context.Context,
	seq int64,
	enabled bool,
) (bool, error) {
	b.intentCalls++
	b.lastSequence = seq
	b.lastEnabled = enabled
	b.seq, b.enabled = seq, enabled
	return b.intentResult, b.intentErr
}
func (b *fakeVoiceBackend) GetVoiceStatus() voiceapp.VoiceStatus { return b.status }
func (b *fakeVoiceBackend) SetVolume(volume float64) {
	b.volumeCalls++
	b.volume = volume
}
func (b *fakeVoiceBackend) ListAudioDevices(context.Context) (voiceports.AudioDevices, error) {
	b.devicesCalls++
	return b.devices, b.devicesErr
}
func (b *fakeVoiceBackend) StartMicMonitor(_ context.Context, deviceID string) error {
	b.startCalls++
	b.monitorID = deviceID
	return b.startErr
}
func (b *fakeVoiceBackend) StopMicMonitor(context.Context) error {
	b.stopCalls++
	return b.stopErr
}
func (b *fakeVoiceBackend) GetVoiceDraft() voiceapp.VoiceDraftEvent { return b.draft }

func (b *fakeVoiceBackend) DismissVoiceDraft(context.Context) error {
	if b.dismissErr != nil {
		return b.dismissErr
	}
	b.draftDismissed = true
	return nil
}

func (b *fakeVoiceBackend) StopPlayback(_ context.Context, id string) error {
	b.playbackCalls++
	b.stopped = id
	return b.playbackErr
}
