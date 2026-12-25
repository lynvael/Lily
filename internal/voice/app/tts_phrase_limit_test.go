package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/voice/domain"
)

const (
	phraseLimitLongReply = "This sentence is quite long for a small limit. Short second sentence."
	phraseLimitFirstPart = "This sentence is quite long for a small limit."
	phraseLimitTailPart  = "Short second sentence."
)

func ttsRequestTexts(env *testEnv) []string {
	reqs := env.ttsFactory.requestsSnapshot()
	out := make([]string, len(reqs))
	for i, req := range reqs {
		out[i] = req.Text
	}
	return out
}

func TestTTSPhraseLimitAppliedPerReply(t *testing.T) {
	whole := []string{phraseLimitLongReply}
	split := []string{phraseLimitFirstPart, phraseLimitTailPart}
	tests := []struct {
		name  string
		limit int
		want  []string
	}{
		{name: "preference 20 splits", limit: 20, want: split},
		{name: "preference 40 splits", limit: 40, want: split},
		{name: "preference 120 buffers whole reply", limit: 120, want: whole},
		{name: "preference 1000 buffers whole reply", limit: 1000, want: whole},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setTTSPhraseLimit(tc.limit)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
			env.dialogue.addReply(phraseLimitLongReply)
			env.start()
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitLastStateAfter(mark, domain.VoiceListening, "")
			env.waitFor("tts phrases synthesized", func() bool {
				return len(env.ttsFactory.requestsSnapshot()) == len(tc.want)
			})
			require.Equal(t, tc.want, ttsRequestTexts(env))
		})
	}
}

func TestTTSPhraseLimitAppliesToNextReply(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setTTSPhraseLimit(120)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "hello").fn)
	env.dialogue.addReply(phraseLimitLongReply)
	env.dialogue.addReply(phraseLimitLongReply)
	env.start()
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	env.waitFor("first reply voiced", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 1
	})
	require.Equal(t, []string{phraseLimitLongReply}, ttsRequestTexts(env))

	env.prefs.setTTSPhraseLimit(40)
	mark = env.stateMark()
	env.feedSegment(8)
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	env.waitFor("second reply split into two phrases", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 3
	})
	require.Equal(t, []string{
		phraseLimitLongReply,
		phraseLimitFirstPart,
		phraseLimitTailPart,
	}, ttsRequestTexts(env))
}

func TestTTSPhraseLimitInFlightReplyKeepsSplitter(t *testing.T) {
	env := newTestEnv(t)
	env.prefs.setTTSPhraseLimit(120)
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello", "hello").fn)
	release := make(chan struct{})
	env.dialogue.addWaitThenReply(release, phraseLimitLongReply)
	env.dialogue.addReply(phraseLimitLongReply)
	env.start()
	env.enableMic()

	env.feedSegment(8)
	env.waitFor("turn created with splitter", func() bool {
		started := false
		env.svc.postWait(context.Background(), func() { started = env.svc.turn != nil })
		return started
	})
	env.prefs.setTTSPhraseLimit(40)
	close(release)

	env.waitListeningClean(1)
	env.waitFor("in-flight reply voiced as one phrase", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 1
	})
	require.Equal(t, []string{phraseLimitLongReply}, ttsRequestTexts(env))

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	env.waitFor("next reply split into two phrases", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 3
	})
	require.Equal(t, []string{
		phraseLimitLongReply,
		phraseLimitFirstPart,
		phraseLimitTailPart,
	}, ttsRequestTexts(env))
}

func TestTTSPhraseLimitReadErrorFallsBackToDefault(t *testing.T) {
	handler := &captureLogHandler{}
	env := newTestEnv(t)
	env.prefs.setTTSPhraseLimit(40)
	env.prefs.setTTSPhraseLimitErr(errors.New("settings unavailable"))
	env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
	env.dialogue.addReply(phraseLimitLongReply)
	env.start(WithLogger(slog.New(handler)))
	env.enableMic()

	mark := env.stateMark()
	env.feedSegment(8)
	env.waitLastStateAfter(mark, domain.VoiceListening, "")
	env.waitFor("reply voiced as one default-sized phrase", func() bool {
		return len(env.ttsFactory.requestsSnapshot()) == 1
	})
	require.Equal(t, []string{phraseLimitLongReply}, ttsRequestTexts(env))
	_, ok := handler.find("voice: read tts phrase limit preference, using default", slog.LevelWarn)
	require.True(t, ok)
}

func TestTTSPhraseLimitNonPositiveFallsBackToDefault(t *testing.T) {
	tests := []struct {
		name  string
		limit int
	}{
		{name: "zero", limit: 0},
		{name: "negative", limit: -5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := &captureLogHandler{}
			env := newTestEnv(t)
			env.prefs.setTTSPhraseLimit(tc.limit)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
			env.dialogue.addReply(phraseLimitLongReply)
			env.start(WithLogger(slog.New(handler)))
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitLastStateAfter(mark, domain.VoiceListening, "")
			env.waitFor("reply voiced as one default-sized phrase", func() bool {
				return len(env.ttsFactory.requestsSnapshot()) == 1
			})
			require.Equal(t, []string{phraseLimitLongReply}, ttsRequestTexts(env))
			rec, ok := handler.find("voice: tts phrase limit preference out of range, using default", slog.LevelWarn)
			require.True(t, ok)
			require.EqualValues(t, tc.limit, rec.attrs["limit"])
		})
	}
}

func TestTTSPhraseLimitStaticConfigSkipsPreference(t *testing.T) {
	tests := []struct {
		name       string
		static     int
		preference int
		reply      string
		want       []string
	}{
		{
			name:       "static small limit splits over preference",
			static:     1,
			preference: 120,
			reply:      "Hi! Ok.",
			want:       []string{"Hi!", "Ok."},
		},
		{
			name:       "static large limit buffers over small preference",
			static:     1000,
			preference: 20,
			reply:      phraseLimitLongReply,
			want:       []string{phraseLimitLongReply},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t)
			env.prefs.setTTSPhraseLimit(tc.preference)
			env.sttFactory.setTranscribeFn(newTranscriptScript("hello").fn)
			env.dialogue.addReply(tc.reply)
			env.start(WithSentenceSplitterConfig(SentenceSplitterConfig{SoftLimitRunes: tc.static}))
			env.enableMic()

			mark := env.stateMark()
			env.feedSegment(8)
			env.waitLastStateAfter(mark, domain.VoiceListening, "")
			env.waitFor("tts phrases synthesized", func() bool {
				return len(env.ttsFactory.requestsSnapshot()) == len(tc.want)
			})
			require.Equal(t, tc.want, ttsRequestTexts(env))
			require.Equal(t, 0, env.prefs.phraseLimitCalls())
		})
	}
}
