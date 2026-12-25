package ui_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/ui"
)

type fakeJournalBackend struct {
	openBounds  []*ui.JournalBounds
	openErr     error
	info        ui.JournalInfo
	infoErr     error
	tailReqs    []ui.JournalTailRequest
	tail        ui.JournalTail
	tailErr     error
	sinceReqs   []ui.JournalSinceRequest
	since       ui.JournalBatch
	sinceErr    error
	levelInputs []string
	levelResult ui.RecordingLevelResult
	levelErr    error
	locations   []string
	locationErr error
}

func (f *fakeJournalBackend) OpenJournal(bounds *ui.JournalBounds) error {
	f.openBounds = append(f.openBounds, bounds)
	return f.openErr
}

func (f *fakeJournalBackend) GetJournalInfo() (ui.JournalInfo, error) {
	return f.info, f.infoErr
}

func (f *fakeJournalBackend) ReadJournalTail(req ui.JournalTailRequest) (ui.JournalTail, error) {
	f.tailReqs = append(f.tailReqs, req)
	if f.tailErr != nil {
		return ui.JournalTail{}, f.tailErr
	}
	return f.tail, nil
}

func (f *fakeJournalBackend) ReadJournalSince(req ui.JournalSinceRequest) (ui.JournalBatch, error) {
	f.sinceReqs = append(f.sinceReqs, req)
	if f.sinceErr != nil {
		return ui.JournalBatch{}, f.sinceErr
	}
	return f.since, nil
}

func (f *fakeJournalBackend) SetRecordingLevel(level string) (ui.RecordingLevelResult, error) {
	f.levelInputs = append(f.levelInputs, level)
	if f.levelErr != nil {
		return ui.RecordingLevelResult{}, f.levelErr
	}
	return f.levelResult, nil
}

func (f *fakeJournalBackend) OpenJournalLocation(source string) error {
	f.locations = append(f.locations, source)
	return f.locationErr
}

func TestJournalServiceOpenJournal(t *testing.T) {
	backend := &fakeJournalBackend{}
	svc := ui.NewJournalService(backend)

	bounds := &ui.JournalBounds{Width: 1000, Height: 700, X: 10, Y: 20}
	require.NoError(t, svc.OpenJournal(bounds))
	require.NoError(t, svc.OpenJournal(nil))
	require.Len(t, backend.openBounds, 2)
	require.Same(t, bounds, backend.openBounds[0])
	require.Nil(t, backend.openBounds[1])

	boom := errors.New("boom")
	backend.openErr = boom
	err := svc.OpenJournal(nil)
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: open journal: boom")
}

func TestJournalServiceGetJournalInfo(t *testing.T) {
	backend := &fakeJournalBackend{info: ui.JournalInfo{
		LogPath:           "C:/logs/lily.log",
		BackupPath:        "C:/logs/lily.log.1",
		FileSizeBytes:     1234,
		MaxFileSizeBytes:  5 << 20,
		BackupAvailable:   true,
		RecordingLevel:    "debug",
		LevelEditable:     true,
		LevelLockedReason: "",
		AppliesLive:       true,
		RestartRequired:   false,
	}}
	svc := ui.NewJournalService(backend)

	info, err := svc.GetJournalInfo()
	require.NoError(t, err)
	require.Equal(t, backend.info, info)

	boom := errors.New("boom")
	backend.infoErr = boom
	_, err = svc.GetJournalInfo()
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: get journal info: boom")
}

func TestJournalServiceReadJournalTail(t *testing.T) {
	tests := []struct {
		name    string
		req     ui.JournalTailRequest
		wantReq ui.JournalTailRequest
	}{
		{
			name:    "defaults for zero limits",
			req:     ui.JournalTailRequest{Source: "current"},
			wantReq: ui.JournalTailRequest{Source: "current", MaxLines: 1000, MaxBytes: 1 << 20},
		},
		{
			name:    "defaults for negative limits",
			req:     ui.JournalTailRequest{Source: "previous", MaxLines: -5, MaxBytes: -1},
			wantReq: ui.JournalTailRequest{Source: "previous", MaxLines: 1000, MaxBytes: 1 << 20},
		},
		{
			name:    "caps oversized limits",
			req:     ui.JournalTailRequest{Source: "current", MaxLines: 99999, MaxBytes: 1 << 30},
			wantReq: ui.JournalTailRequest{Source: "current", MaxLines: 5000, MaxBytes: 1 << 20},
		},
		{
			name:    "keeps explicit limits in range",
			req:     ui.JournalTailRequest{Source: "current", MaxLines: 250, MaxBytes: 4096},
			wantReq: ui.JournalTailRequest{Source: "current", MaxLines: 250, MaxBytes: 4096},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeJournalBackend{tail: ui.JournalTail{
				Source:        tc.req.Source,
				Generation:    "gen-1",
				FileSizeBytes: 42,
				Truncated:     true,
				Lines:         nil,
				NextOffset:    40,
			}}
			svc := ui.NewJournalService(backend)

			tail, err := svc.ReadJournalTail(tc.req)
			require.NoError(t, err)
			require.Equal(t, []ui.JournalTailRequest{tc.wantReq}, backend.tailReqs)
			require.NotNil(t, tail.Lines)
			require.Empty(t, tail.Lines)
			require.Equal(t, "gen-1", tail.Generation)
			require.Equal(t, tc.req.Source, tail.Source)
			require.EqualValues(t, 42, tail.FileSizeBytes)
			require.EqualValues(t, 40, tail.NextOffset)
			require.True(t, tail.Truncated)
		})
	}
}

func TestJournalServiceReadJournalTailValidation(t *testing.T) {
	for _, source := range []string{"", "bogus", "Current"} {
		backend := &fakeJournalBackend{}
		svc := ui.NewJournalService(backend)
		_, err := svc.ReadJournalTail(ui.JournalTailRequest{Source: source})
		require.Error(t, err)
		require.Contains(t, err.Error(), "ui: read journal tail")
		require.Empty(t, backend.tailReqs)
	}

	boom := errors.New("boom")
	backend := &fakeJournalBackend{tailErr: boom}
	svc := ui.NewJournalService(backend)
	_, err := svc.ReadJournalTail(ui.JournalTailRequest{Source: "current"})
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: read journal tail: boom")
}

func TestJournalServiceReadJournalSince(t *testing.T) {
	tests := []struct {
		name    string
		req     ui.JournalSinceRequest
		wantReq ui.JournalSinceRequest
	}{
		{
			name:    "defaults and negative offset",
			req:     ui.JournalSinceRequest{Source: "current", OffsetBytes: -10, Generation: "g1"},
			wantReq: ui.JournalSinceRequest{Source: "current", OffsetBytes: 0, Generation: "g1", MaxBytes: 256 << 10},
		},
		{
			name:    "caps max bytes",
			req:     ui.JournalSinceRequest{Source: "previous", OffsetBytes: 7, Generation: "g2", MaxBytes: 1 << 30},
			wantReq: ui.JournalSinceRequest{Source: "previous", OffsetBytes: 7, Generation: "g2", MaxBytes: 1 << 20},
		},
		{
			name:    "keeps explicit max bytes",
			req:     ui.JournalSinceRequest{Source: "current", OffsetBytes: 7, Generation: "g3", MaxBytes: 4096},
			wantReq: ui.JournalSinceRequest{Source: "current", OffsetBytes: 7, Generation: "g3", MaxBytes: 4096},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := &fakeJournalBackend{since: ui.JournalBatch{
				Generation:    "g-new",
				FileSizeBytes: 100,
				Lines:         nil,
				NextOffset:    90,
				Rotated:       true,
			}}
			svc := ui.NewJournalService(backend)

			batch, err := svc.ReadJournalSince(tc.req)
			require.NoError(t, err)
			require.Equal(t, []ui.JournalSinceRequest{tc.wantReq}, backend.sinceReqs)
			require.NotNil(t, batch.Lines)
			require.Empty(t, batch.Lines)
			require.Equal(t, "g-new", batch.Generation)
			require.EqualValues(t, 100, batch.FileSizeBytes)
			require.EqualValues(t, 90, batch.NextOffset)
			require.True(t, batch.Rotated)
		})
	}
}

func TestJournalServiceReadJournalSinceValidation(t *testing.T) {
	for _, source := range []string{"", "bogus"} {
		backend := &fakeJournalBackend{}
		svc := ui.NewJournalService(backend)
		_, err := svc.ReadJournalSince(ui.JournalSinceRequest{Source: source})
		require.Error(t, err)
		require.Contains(t, err.Error(), "ui: read journal since")
		require.Empty(t, backend.sinceReqs)
	}

	boom := errors.New("boom")
	backend := &fakeJournalBackend{sinceErr: boom}
	svc := ui.NewJournalService(backend)
	_, err := svc.ReadJournalSince(ui.JournalSinceRequest{Source: "current"})
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: read journal since: boom")
}

func TestJournalServiceSetRecordingLevel(t *testing.T) {
	backend := &fakeJournalBackend{levelResult: ui.RecordingLevelResult{
		RecordingLevel: "warn",
		Persisted:      true,
		AppliedLive:    true,
	}}
	svc := ui.NewJournalService(backend)

	result, err := svc.SetRecordingLevel("WARNING")
	require.NoError(t, err)
	require.Equal(t, []string{"WARNING"}, backend.levelInputs)
	require.Equal(t, backend.levelResult, result)

	boom := errors.New("boom")
	backend.levelErr = boom
	_, err = svc.SetRecordingLevel("info")
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: set recording level: boom")
}

func TestJournalServiceOpenJournalLocation(t *testing.T) {
	backend := &fakeJournalBackend{}
	svc := ui.NewJournalService(backend)

	require.NoError(t, svc.OpenJournalLocation("current"))
	require.NoError(t, svc.OpenJournalLocation("previous"))
	require.Equal(t, []string{"current", "previous"}, backend.locations)

	for _, source := range []string{"", "bogus"} {
		err := svc.OpenJournalLocation(source)
		require.Error(t, err)
		require.Contains(t, err.Error(), "ui: open journal location")
	}
	require.Len(t, backend.locations, 2)

	boom := errors.New("boom")
	backend.locationErr = boom
	err := svc.OpenJournalLocation("current")
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "ui: open journal location: boom")
}

func TestJournalDTOJSONContract(t *testing.T) {
	info := ui.JournalInfo{
		LogPath:           "lily.log",
		BackupPath:        "lily.log.1",
		FileSizeBytes:     10,
		MaxFileSizeBytes:  20,
		BackupAvailable:   true,
		RecordingLevel:    "debug",
		LevelEditable:     false,
		LevelLockedReason: "env",
		AppliesLive:       true,
		RestartRequired:   false,
	}
	payload, err := json.Marshal(info)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"logPath":"lily.log",
		"backupPath":"lily.log.1",
		"fileSizeBytes":10,
		"maxFileSizeBytes":20,
		"backupAvailable":true,
		"recordingLevel":"debug",
		"levelEditable":false,
		"levelLockedReason":"env",
		"appliesLive":true,
		"restartRequired":false
	}`, string(payload))

	tail := ui.JournalTail{
		Source:        "current",
		Generation:    "g1",
		FileSizeBytes: 12,
		Truncated:     true,
		Lines:         []string{"a"},
		NextOffset:    8,
	}
	payload, err = json.Marshal(tail)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"source":"current",
		"generation":"g1",
		"fileSizeBytes":12,
		"truncated":true,
		"lines":["a"],
		"nextOffset":8
	}`, string(payload))

	batch := ui.JournalBatch{
		Generation:    "g2",
		FileSizeBytes: 20,
		Lines:         []string{},
		NextOffset:    18,
		Rotated:       true,
	}
	payload, err = json.Marshal(batch)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"generation":"g2",
		"fileSizeBytes":20,
		"lines":[],
		"nextOffset":18,
		"rotated":true
	}`, string(payload))

	req := ui.JournalSinceRequest{Source: "current", OffsetBytes: 4, Generation: "g1", MaxBytes: 1024}
	payload, err = json.Marshal(req)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"source":"current",
		"offsetBytes":4,
		"generation":"g1",
		"maxBytes":1024
	}`, string(payload))

	bounds := ui.JournalBounds{Width: 640, Height: 420, X: 1, Y: 2}
	payload, err = json.Marshal(bounds)
	require.NoError(t, err)
	require.JSONEq(t, `{"width":640,"height":420,"x":1,"y":2}`, string(payload))

	levelResult := ui.RecordingLevelResult{RecordingLevel: "warn", Persisted: true, AppliedLive: true}
	payload, err = json.Marshal(levelResult)
	require.NoError(t, err)
	require.JSONEq(t, `{"recordingLevel":"warn","persisted":true,"appliedLive":true}`, string(payload))
}
