# Graph Report - Lily  (2026-12-25)

## Corpus Check
- 343 files · ~407,181 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 5171 nodes · 20525 edges · 177 communities (157 shown, 20 thin omitted)
- Extraction: 80% EXTRACTED · 20% INFERRED · 0% AMBIGUOUS · INFERRED: 4146 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8048c655`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice/ports/ports.go
- turnState
- time.Time
- ProfileID
- backend.ts
- testEnv
- llm/openai/openai_test.go
- createWailsBackend
- Settings
- context.Context
- testing.T
- Profile
- VoiceBackend
- MockBackend
- fakeSTTFactory
- adapter_test.go
- Service
- backend.ts
- newTestEnv
- .waitFor
- ProfileID
- sileroonnx/model.go
- ConversationID
- captureLogHandler
- NewProfilesService
- go_pkg_time
- package.json
- go_pkg_github_com_stretchr_testify_require
- encodeVoiceEvent
- config/config_test.go
- VoiceSessionID
- ChatChunk
- New
- newVoiceBackend
- Backend
- speexdsp_cgo_test.go
- ToPlayback
- .disableMic
- fakePlaybackStream
- .Emit
- NewSegmenter
- journalFormat.ts
- fakeDialogue
- New
- go_pkg_context
- with
- dto.go
- newSampleQueue
- Button
- fakeCaptureStream
- TestAECEndToEndWithRealAdapter
- NewConversationID
- New
- time.Duration
- planRequestBudget
- SynthesizeRequest
- journalStream.ts
- wailsBackend.ts
- JournalApp.tsx
- newTestDB
- ChatRequest
- db_test.go
- detector_test.go
- SpeechUsageEntry
- buildModel
- .OpenCapture
- sync.Once
- AudioChunk
- ReplyStats
- net/http.Response
- recordingSink
- Service
- replyRun
- ReferenceRing
- logging_test.go
- setupWithOptions
- errorMessage
- EventSink
- EventSink
- compilerOptions
- AudioDevices
- NewJournalService
- frameQueue
- eventBuffer
- NewSettingsService
- .Open
- sentence.go
- logfile_test.go
- statsFormat.ts
- conversation/app/service_test.go
- components.json
- context.CancelFunc
- testEnv
- journalAdapter
- voice_session_test.go
- isRecord
- VoiceServiceModule
- ReplyEvent
- updates
- playbackStream
- newTestService
- DialogueStream
- TestPhraseQueueBackpressure
- sequenceSink
- build.sh
- capturePipeline
- listDevices
- VoiceBackend
- EventSink
- VoiceSession
- vars
- tasks
- NewConversationID
- usageAdapter
- arbiter.go
- .golangci.yml
- task
- rotatingWriter
- newFixture
- rules
- exclusions
- includes
- Summarize
- linters
- DecodeWAV
- fetch:onnxruntime
- vite-env.d.ts
- conversation-boundaries
- conversation-domain-isolation
- domain-purity
- engines-purity
- platform-purity
- StatsPanel.tsx
- wailsJournalHost
- go_pkg_fmt
- fetch-onnxruntime.ps1
- build:server
- package
- run
- run:server
- setup:docker
- github.com/lynvael/Lily
- gatedSink
- audio-purity
- settings-app-boundaries
- context.Context
- Kind
- monitor_test.go
- .TranscriptReady
- newTestCaptureStream
- logfile.go
- cancelThenEOFStream
- DialogueSummary
- JournalBounds
- Reader
- loadVoiceService
- EncodeWAVPCM16
- Record
- VoiceConversationCreatedEvent
- domain/usage_test.go
- VoiceReplyDeltaEvent
- VoiceReplyFailedEvent
- .AttachMainWindow
- DialogueEvent
- .SpeechEnded
- normalizeJournalTail
- eventRecordingStore
- usage-boundaries
- voice-boundaries
- .InterruptionDecided
- normalizeProfile
- lockedBuffer
- usageInsertRow

## God Nodes (most connected - your core abstractions)
1. `Service` - 127 edges
2. `ProfileID` - 123 edges
3. `newTestEnv()` - 120 edges
4. `MockBackend` - 85 edges
5. `ConversationID` - 74 edges
6. `Conversation` - 70 edges
7. `createConversation()` - 62 edges
8. `Settings` - 59 edges
9. `Profile` - 58 edges
10. `SettingsScreen()` - 57 edges

## Surprising Connections (you probably didn't know these)
- `main()` --calls--> `Run()`  [EXTRACTED]
  cmd/lily/main.go → internal/bootstrap/app.go
- `Run()` --calls--> `NewConversationRepository()`  [EXTRACTED]
  internal/bootstrap/app.go → adapters/persistence/sqlite/conversation_repository.go
- `Run()` --calls--> `Open()`  [EXTRACTED]
  internal/bootstrap/app.go → adapters/persistence/sqlite/db.go
- `Run()` --calls--> `NewUsageRepository()`  [EXTRACTED]
  internal/bootstrap/app.go → adapters/persistence/sqlite/usage_repository.go
- `Run()` --calls--> `NewProfileStore()`  [EXTRACTED]
  internal/bootstrap/app.go → adapters/settings/file/profiles.go

## Import Cycles
- 2-file cycle: `adapters/arbiter/decision/arbiter_test.go -> adapters/arbiter/decision/context_window_test.go -> adapters/arbiter/decision/arbiter_test.go`
- 2-file cycle: `adapters/settings/file/profiles_test.go -> adapters/settings/file/store_test.go -> adapters/settings/file/profiles_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/stream_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/stream_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/idle_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/idle_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/idle_test.go`

## Communities (177 total, 20 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.05
Nodes (61): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+53 more)

### Community 1 - "voice/ports/ports.go"
Cohesion: 0.09
Nodes (49): floatPtr(), paramSpecs(), parseContextWindow(), paramsFromDomain(), Params, parseParams(), paramSpecs(), parseParams() (+41 more)

### Community 2 - "turnState"
Cohesion: 0.26
Nodes (4): turnFailure, turnState, errorText(), replyFailureText()

### Community 3 - "time.Time"
Cohesion: 0.08
Nodes (32): parseRole(), parseStatus(), restoreMessage(), testClock, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyStarted, ConversationCreated (+24 more)

### Community 4 - "ProfileID"
Cohesion: 0.17
Nodes (13): contextWindow(), withContextError(), fakeChatFactory, memFactory, e2eTTSFactory, engineCatalog, Arbiter, fakeDecisionFactory (+5 more)

### Community 5 - "backend.ts"
Cohesion: 0.03
Nodes (75): ADR-0006, zustand@^5.1.1, DECISION_LABEL, STATE_LABEL, VoiceIndicator(), AudioDevices, ContextOccupancy, ConversationCreatedEvent (+67 more)

### Community 6 - "testEnv"
Cohesion: 0.13
Nodes (21): VoiceState, containsFloat(), TestInitialVolumeAndLiveSetVolume(), TestRepeatedCyclesNoGoroutineLeak(), TestCaptureDeviceSelection(), TestCaptureReadErrorTurnsMicOff(), TestPlaybackDeviceFallback(), TestDisableMicStates() (+13 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.15
Nodes (45): Config, Option, TestStreamTimeoutConfiguration(), New(), sampleRequest(), sseHandler(), TestCloseIdempotent(), testConfig() (+37 more)

### Community 8 - "createWailsBackend"
Cohesion: 0.08
Nodes (8): createWailsBackend(), loadChatService(), loadSettingsService(), normalizeConversation(), normalizeMessage(), normalizeSecretStatus(), normalizeSettings(), settingsCall()

### Community 9 - "Settings"
Cohesion: 0.08
Nodes (45): New(), sampleSettings(), TestStoreSaveCreatesDirectory(), TestStoreSaveLoadRoundTrip(), TestStoreSaveOverwrites(), memProfile, staticProfileProvider, dialogueProfiles (+37 more)

### Community 10 - "context.Context"
Cohesion: 0.04
Nodes (44): New(), newBackend(), TestNonWindowsBackendUnavailable(), targetName(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef() (+36 more)

### Community 11 - "testing.T"
Cohesion: 0.04
Nodes (73): TestDefaultPrompts(), NewProfileStore(), sampleCatalog(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles() (+65 more)

### Community 12 - "Profile"
Cohesion: 0.04
Nodes (78): DecisionDescriptor(), floatPtr(), ValidateDecisionProfile(), TestDecisionDescriptor(), testProfile(), TestValidateDecisionProfile(), LLMDescriptor(), TestDescriptor() (+70 more)

### Community 13 - "VoiceBackend"
Cohesion: 0.14
Nodes (4): VoiceStatus, unavailableVoiceBackend, TestUnavailableVoiceBackend(), fakeVoiceBackend

### Community 14 - "MockBackend"
Cohesion: 0.05
Nodes (18): Conversation, EngineProfile, JournalBatch, JournalTail, ProfileInput, RecordingLevelResult, delay(), deriveSecretRef() (+10 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.15
Nodes (8): fakeSTTFactory, fakeTranscriber, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest, Transcript

### Community 16 - "adapter_test.go"
Cohesion: 0.23
Nodes (7): decodePlaybackF32(), TestPlaybackSourceFillNoAllocs(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), countingReference, recordingReference, RenderReference

### Community 17 - "Service"
Cohesion: 0.11
Nodes (6): captureAttempt, ensurePlaybackResult, sttResult, finite(), Service, NewService()

### Community 18 - "backend.ts"
Cohesion: 0.07
Nodes (45): Input(), Switch(), MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions (+37 more)

### Community 19 - "newTestEnv"
Cohesion: 0.13
Nodes (36): TestCaptureResampleAndDownmix(), TestVolumeWhileUnavailableAndStopIdempotent(), TestPlaybackReferenceNilWithoutAEC(), TestBargeInToggleResetsVADAndSegmenter(), TestDefaultArbiterTimeout(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(), TestEventsAfterReplyTerminalAreIgnored(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback() (+28 more)

### Community 20 - ".waitFor"
Cohesion: 0.22
Nodes (44): fakeMessage, transcriptScript, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply() (+36 more)

### Community 21 - "ProfileID"
Cohesion: 0.07
Nodes (17): fakeProfiles, ProfileInUseError, ProfileUsage, profileLookup, registryFactory, EngineType, ProfileID, SecretRefFor() (+9 more)

### Community 22 - "sileroonnx/model.go"
Cohesion: 0.28
Nodes (11): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+3 more)

### Community 23 - "ConversationID"
Cohesion: 0.13
Nodes (23): syncMessages(), upsertConversation(), syncMessageStats(), memStore, dialogueMemStore, Conversation, cloneDialogueConversation(), newDialogueMemStore() (+15 more)

### Community 24 - "captureLogHandler"
Cohesion: 0.10
Nodes (12): capturedLogRecord, captureLogHandler, CanonicalLevel(), canonicalSlogLevel(), New(), newLevel(), parseLevel(), slogLevel() (+4 more)

### Community 25 - "NewProfilesService"
Cohesion: 0.08
Nodes (23): TestServiceSecrets(), validateSecretRef(), degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend(), TestProfilesServiceCreateProfile() (+15 more)

### Community 26 - "go_pkg_time"
Cohesion: 0.18
Nodes (6): MicLevelSink, speechRequest, formField, speechRequest, transcriptionDTO, zeroReader

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (41): devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5, @tailwindcss/vite@^4.3.5 (+33 more)

### Community 28 - "go_pkg_github_com_stretchr_testify_require"
Cohesion: 0.09
Nodes (42): derefInt(), findAnswer(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), buildRequestBody(), hasRejectionPhrase(), mapBadRequestError() (+34 more)

### Community 29 - "encodeVoiceEvent"
Cohesion: 0.47
Nodes (6): decodeVoiceEvent(), encodeVoiceEvent(), voiceEventKind(), TestVoiceEventKindsMatchUIEvents(), TestVoiceEventCodecErrors(), TestVoiceEventCodecRoundTrip()

### Community 30 - "config/config_test.go"
Cohesion: 0.08
Nodes (40): Config, scalarConfig, staticProvider, newSecretStore(), writeFileAtomic(), ConfigFilePath(), DefaultConfigDir(), EnvFilePath() (+32 more)

### Community 31 - "VoiceSessionID"
Cohesion: 0.05
Nodes (25): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+17 more)

### Community 32 - "ChatChunk"
Cohesion: 0.10
Nodes (11): mapFinishReason(), parseChunk(), blockingStream, ignoreCancelStream, memStream, releaseStream, scriptedStream, dialogueChatStream (+3 more)

### Community 33 - "New"
Cohesion: 0.11
Nodes (53): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), normalizeLanguage(), normalizeParams(), resolveFormat(), responseFormatOrDefault() (+45 more)

### Community 34 - "newVoiceBackend"
Cohesion: 0.15
Nodes (20): New(), TestNewValidation(), WithDecisionTimeout(), WithLogger(), Dependencies, voiceCloser, voiceDependencies, Option (+12 more)

### Community 36 - "speexdsp_cgo_test.go"
Cohesion: 0.06
Nodes (72): absInt(), defaultAlignConfig(), estimateLag(), frameRMS(), newAligner(), newEstimateScratch(), newSampleHistory(), samplesToDuration() (+64 more)

### Community 37 - "ToPlayback"
Cohesion: 0.30
Nodes (11): PlaybackConverter, upmix(), NewPlaybackConverter(), TestPlaybackConverterAppendsToDst(), TestPlaybackConverterEmptyChunk(), TestPlaybackConverterReusedDstNoAllocs(), TestPlaybackConverterStereoUpmix(), TestPlaybackConverterStreamingMatchesToPlayback() (+3 more)

### Community 38 - ".disableMic"
Cohesion: 0.19
Nodes (20): fakeEchoCanceller, fakeEchoFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious() (+12 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (16): fakeAudioOutput, fakePlaybackStream, playbackReference, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream() (+8 more)

### Community 40 - ".Emit"
Cohesion: 0.21
Nodes (6): VoiceMicLevelEvent, VoiceReplyDoneEvent, NewVoiceEventSink(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 41 - "NewSegmenter"
Cohesion: 0.14
Nodes (20): ProcessResult, Segment, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), NewSegmenter() (+12 more)

### Community 42 - "journalFormat.ts"
Cohesion: 0.05
Nodes (76): @wailsio/runtime@3.1.0, copyTextToClipboard(), JournalDetail(), JournalDetailProps, JournalFooter(), Separator(), detailHeaderMessage(), detailHeaderTime() (+68 more)

### Community 43 - "fakeDialogue"
Cohesion: 0.20
Nodes (6): dialogueRequest, fakeConversation, fakeDialogue, replyScript, newFakeDialogue(), newFakeReplyStream()

### Community 44 - "New"
Cohesion: 0.18
Nodes (25): Option, TestRequestTimeoutConfiguration(), New(), NewTranscriber(), TestCloseIdempotent(), TestFactoryRegistryBuild(), TestNewValidation(), TestTranscribeContextErrors() (+17 more)

### Community 45 - "go_pkg_context"
Cohesion: 0.19
Nodes (10): contextAwareStream, createConversationResult, ContextWindowReporter, ptr(), TestUpdateDefaultModelArgsJSONContract(), conversationRow, messageUpsert, statsStepJSON (+2 more)

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (39): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+31 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.23
Nodes (14): TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext(), TestSampleQueueWaitEmptyBroadcastsToAllWaiters(), TestSampleQueueWrapsAround(), TestSampleQueueWriteBlocksAndResumes(), TestSampleQueueWriteHonoursContext() (+6 more)

### Community 49 - "Button"
Cohesion: 0.06
Nodes (45): App(), AppSidebar(), handleOpenJournal(), NAV_ITEMS, root, rootElement, ThemeToggle(), Button() (+37 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.11
Nodes (8): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest

### Community 51 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.10
Nodes (9): fakeVAD, openedCapture, e2eVAD, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter() (+1 more)

### Community 52 - "NewConversationID"
Cohesion: 0.07
Nodes (17): getConversation(), loadMessageStats(), convIDFromString(), SendMessageCommand, SendUserMessagesCommand, dialogueAdapter, ConversationID, mapDialogueError() (+9 more)

### Community 53 - "New"
Cohesion: 0.11
Nodes (30): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest() (+22 more)

### Community 54 - "time.Duration"
Cohesion: 0.10
Nodes (25): NewDecisionModel(), TestNewDecisionModelInvalidProfile(), config, NewChatModel(), WithLogger(), config, NewSynthesizer(), WithLogger() (+17 more)

### Community 55 - "planRequestBudget"
Cohesion: 0.05
Nodes (55): AppTool, createConversationTool, fakeTool, memTool, overlayRegistry, pendingToolCall, requestBudget, toolCallAccumulator (+47 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.13
Nodes (11): newClipStream(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, newFakeTTSFactory(), clipStream, AudioClip (+3 more)

### Community 57 - "journalStream.ts"
Cohesion: 0.09
Nodes (29): JournalFooterProps, formatClockTime(), ParsedJournalLine, JournalItem, JournalLineItem, initialJournalStreamState(), isMissingFileError(), JOURNAL_BACKFILL_CHUNK_BYTES (+21 more)

### Community 58 - "wailsBackend.ts"
Cohesion: 0.07
Nodes (35): AudioDevice, EngineCapabilities, InterruptionDecision, ReplyStepStats, ToolCallStats, chatServiceModules, ConversationCreatedPayload, firstLoader() (+27 more)

### Community 59 - "JournalApp.tsx"
Cohesion: 0.08
Nodes (30): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, recharts@^3.11.3 (+22 more)

### Community 60 - "newTestDB"
Cohesion: 0.26
Nodes (33): NewConversationRepository(), assertConversationStored(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage() (+25 more)

### Community 61 - "ChatRequest"
Cohesion: 0.09
Nodes (13): TestContextWindowTokens(), budgetTestModel, fakeChatModel, memModel, plainBudgetModel, reportingModel, requestLog, windowedChatModel (+5 more)

### Community 62 - "db_test.go"
Cohesion: 0.13
Nodes (28): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+20 more)

### Community 63 - "detector_test.go"
Cohesion: 0.07
Nodes (40): NewFactory(), callerFile(), cancelledContext(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), mustReadFile(), newDetector() (+32 more)

### Community 64 - "SpeechUsageEntry"
Cohesion: 0.23
Nodes (8): blockingUsageRecorder, recordingVoiceUsage, usageOutcomeFromVoice(), decisionOutcome(), DecisionUsageEntry, SpeechUsageEntry, UsageKind, UsageOutcome

### Community 65 - "buildModel"
Cohesion: 0.15
Nodes (29): containsOption(), buildModel(), testConfig(), TestDecisionModelBadRequestSnippet(), TestDecisionModelBodyTooLarge(), TestDecisionModelCloseIdempotent(), TestDecisionModelContextAlreadyCanceled(), TestDecisionModelContextTimeout() (+21 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.10
Nodes (14): newSSEStream(), newPCMStream(), blockingChatStream, blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody(), TestIdleTimeoutReaderActiveReadsResetTimer() (+6 more)

### Community 68 - "AudioChunk"
Cohesion: 0.22
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 69 - "ReplyStats"
Cohesion: 0.07
Nodes (31): boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps(), restoreMessageStats(), statsStepDuration(), toUsageInsertRow(), MessageCost (+23 more)

### Community 70 - "net/http.Response"
Cohesion: 0.11
Nodes (18): headerTransport, mapStatusError(), captureSTTRequest(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit() (+10 more)

### Community 72 - "Service"
Cohesion: 0.10
Nodes (21): conversationLock, generation, recordedUsageCall, recordingUsageRecorder, roundResult, UsageOutcome, effectiveSystemPrompt(), ReplyStream (+13 more)

### Community 74 - "ReferenceRing"
Cohesion: 0.14
Nodes (17): captureEchoStage, ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate() (+9 more)

### Community 75 - "logging_test.go"
Cohesion: 0.23
Nodes (23): NewWithFile(), captureStderr(), logAllLevels(), readJSONRecords(), readLogFile(), recordMessages(), TestLevelHandleSharedLive(), TestLevelSetterRejectsInvalidAndLeavesLevelUnchanged() (+15 more)

### Community 76 - "setupWithOptions"
Cohesion: 0.22
Nodes (22): newFakeStore(), seedConversation(), TestRecoverInterruptedGenerations(), TestRecoverInterruptedGenerationsErrors(), Option, NewService(), TestSendMessageDirective(), TestSendMessageErrors() (+14 more)

### Community 78 - "EventSink"
Cohesion: 0.19
Nodes (8): fakeEventSpool, deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueueNilSpoolFallback(), TestEventQueuePriorityEviction(), TestEventQueueSpoolErrors()

### Community 79 - "EventSink"
Cohesion: 0.15
Nodes (12): NewEventSpool(), newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), TestEventSpoolPersistsAcrossReopen(), prepareVoiceEventSpool() (+4 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 82 - "NewJournalService"
Cohesion: 0.11
Nodes (14): NewJournalService(), normalizeJournalSource(), normalizeSinceBytes(), normalizeTailBytes(), normalizeTailLines(), TestJournalServiceGetJournalInfo(), TestJournalServiceOpenJournalLocation(), TestJournalServiceReadJournalSince() (+6 more)

### Community 83 - "frameQueue"
Cohesion: 0.20
Nodes (8): captureDataProc(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestFrameQueueDropsOnOverflow(), newFrameQueue(), captureSource, frameQueue, playbackSource

### Community 84 - "eventBuffer"
Cohesion: 0.26
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "NewSettingsService"
Cohesion: 0.15
Nodes (12): TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError(), TestSettingsServiceUpdateDefaultModelMapsParamsToPatch(), TestSettingsServiceUpdateVoiceSettings(), NewSettingsService() (+4 more)

### Community 86 - ".Open"
Cohesion: 0.12
Nodes (13): fakeJournalWindow, fakeJournalWindows, journalScreenProvider, journalWindowHandle, journalWindowOpener, journalWindowOrchestrator, wailsJournalWindow, newJournalWindowOrchestrator() (+5 more)

### Community 87 - "sentence.go"
Cohesion: 0.22
Nodes (15): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), firstBoundary(), isClosingRune(), isTerminator(), NewSentenceSplitter() (+7 more)

### Community 88 - "logfile_test.go"
Cohesion: 0.29
Nodes (23): NewReader(), testReader(), TestReaderInvalidSource(), TestReaderLegacyTextPassedThroughVerbatim(), TestReaderMissingFileReturnsNotExist(), TestReaderRetriesTransientMissingFile(), TestReaderSinceAppendThenRead(), TestReaderSinceBackfillChunks() (+15 more)

### Community 89 - "statsFormat.ts"
Cohesion: 0.06
Nodes (106): ChartConfig, ChartContainer(), ChartContext, ChartContextProps, ChartLegendContent(), ChartStyle(), ChartTooltipContent(), getPayloadConfigFromPayload() (+98 more)

### Community 90 - "conversation/app/service_test.go"
Cohesion: 0.11
Nodes (65): ToolRegistry, newRequestsRecorder(), scriptedToolCallChunk(), compactProfile(), populateOldUnit(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated() (+57 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "context.CancelFunc"
Cohesion: 0.12
Nodes (12): enableState, micMonitorMode, micMonitorRun, micMonitorState, segmentLevel(), TestSegmentLevel(), micLevelFromSamples(), micLevelSmooth() (+4 more)

### Community 93 - "testEnv"
Cohesion: 0.10
Nodes (12): controlledReplyStream, fakeVADFactory, testEnv, turnFailureKind, TestCaptureBufferDropsFramesAndCountsLoss(), TestBargeInFalseDropsFramesDuringSpeaking(), newControlledReplyStream(), runDeferredFailureCase() (+4 more)

### Community 94 - "journalAdapter"
Cohesion: 0.15
Nodes (13): journalAdapter, journalOpener, newJournalAdapter(), TestJournalAdapterGetJournalInfoWithoutReader(), TestJournalAdapterOpenJournalLocation(), TestJournalAdapterReadErrors(), fakeJournalBackend, JournalBatch (+5 more)

### Community 95 - "voice_session_test.go"
Cohesion: 0.22
Nodes (19): Event, capturingSession(), eventNames(), listeningSession(), newSession(), speakingSession(), TestInterruptionDecisionValidate(), TestVoiceSessionBargeInWithoutArbiter() (+11 more)

### Community 96 - "isRecord"
Cohesion: 0.25
Nodes (21): booleanOr(), emptyOverallUsage(), isRecord(), normalizeContext(), normalizeCostBreakdown(), normalizeCostSummary(), normalizeDialogueUsage(), normalizeJournalInfo() (+13 more)

### Community 98 - "ReplyEvent"
Cohesion: 0.15
Nodes (8): ReplyEvent, ReplyEventKind, dialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind(), DialogueEventKind, scriptedReplyStream, signalingReplyStream

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - "newTestService"
Cohesion: 0.08
Nodes (37): newUsageAdapterFixture(), baseBootstrapCatalog(), discardLogger(), newTestEngineCatalog(), newTestSettingsService(), TestEngineCatalogValidatesProfiles(), TestRegistryFactoryResolvesProfile(), TestSettingsSelectArbiterProfileWithEngineCatalog() (+29 more)

### Community 102 - "DialogueStream"
Cohesion: 0.17
Nodes (7): hookDialogue, e2eDialogue, formatConversationContext(), drainReplyStream(), Dialogue, DialogueMessage, DialogueStream

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.24
Nodes (13): itoa(), newCountingDialogueStream(), TestPhraseQueueBackpressure(), Option, TestNewServiceValidation(), WithArbiterTimeout(), WithCaptureBufferCapacity(), WithClock() (+5 more)

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "capturePipeline"
Cohesion: 0.10
Nodes (31): captureFramer, capturePipeline, Frame, Framer, Resampler, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush() (+23 more)

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 108 - "VoiceBackend"
Cohesion: 0.14
Nodes (11): NewVoiceService(), boolText(), floatText(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic(), TestVoiceServiceGetAudioDevices(), TestVoiceServiceGetVoiceStatus(), TestVoiceServiceMicMonitor() (+3 more)

### Community 109 - "EventSink"
Cohesion: 0.12
Nodes (7): blockingSink, EventSink, panicOnceSink, VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 110 - "VoiceSession"
Cohesion: 0.26
Nodes (3): VoiceSession, TestVoiceSessionInvalidTransitionMessage(), TestVoiceSessionTransitionMatrix()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "NewConversationID"
Cohesion: 0.17
Nodes (20): NewConversationID(), NewMessageID(), TestNewIDs(), NewChatService(), TestChatServiceCancelGeneration(), TestChatServiceSendMessageConversationCreated(), TestChatServiceSendMessageEmitterPanicDoesNotStopPump(), TestChatServiceSendMessageFailed() (+12 more)

### Community 114 - "usageAdapter"
Cohesion: 0.15
Nodes (12): usageAdapter, clonePricing(), newUsageAdapter(), usageOutcomeFromConversation(), cloneFloat(), ParsePricing(), ptr(), TestParsePricing() (+4 more)

### Community 115 - "arbiter.go"
Cohesion: 0.20
Nodes (17): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+9 more)

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 119 - "newFixture"
Cohesion: 0.21
Nodes (23): baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors(), TestDecideInputValidation() (+15 more)

### Community 120 - "rules"
Cohesion: 0.20
Nodes (10): deny, files, rules, adapters-boundaries, settings-domain-isolation, voice-domain-isolation, deny, files (+2 more)

### Community 121 - "exclusions"
Cohesion: 0.29
Nodes (8): generated, paths, presets, rules, exclusions, exclusions, linters, path

### Community 122 - "includes"
Cohesion: 0.29
Nodes (7): includes, android, common, darwin, ios, linux, windows

### Community 123 - "Summarize"
Cohesion: 0.21
Nodes (8): costAccum, decodeAccum, ModelRef, profileAccum, ttftAccum, modelRefLess(), Summarize(), TestSummarizeEmpty()

### Community 124 - "linters"
Cohesion: 0.40
Nodes (5): linters, default, enable, settings, depguard

### Community 125 - "DecodeWAV"
Cohesion: 0.16
Nodes (16): Clip, wavChunk, wavSpec, clampSample(), decodeFloat32(), decodePCM16(), DecodeWAV(), parseWAVFmt() (+8 more)

### Community 126 - "fetch:onnxruntime"
Cohesion: 0.50
Nodes (4): cmds, platforms, summary, fetch:onnxruntime

### Community 128 - "conversation-boundaries"
Cohesion: 0.67
Nodes (3): deny, files, conversation-boundaries

### Community 129 - "conversation-domain-isolation"
Cohesion: 0.67
Nodes (3): deny, files, conversation-domain-isolation

### Community 130 - "domain-purity"
Cohesion: 0.67
Nodes (3): deny, files, domain-purity

### Community 131 - "engines-purity"
Cohesion: 0.67
Nodes (3): deny, files, engines-purity

### Community 132 - "platform-purity"
Cohesion: 0.67
Nodes (3): deny, files, platform-purity

### Community 133 - "StatsPanel.tsx"
Cohesion: 0.11
Nodes (27): Label(), Select(), SelectContent(), SelectItem(), SelectScrollDownButton(), SelectScrollUpButton(), SelectTrigger(), SelectValue() (+19 more)

### Community 134 - "wailsJournalHost"
Cohesion: 0.26
Nodes (4): appEmitter, fakeJournalScreens, journalWorkArea, wailsJournalHost

### Community 135 - "go_pkg_fmt"
Cohesion: 0.08
Nodes (13): mapReadError(), TestMapReadError(), SecretResolver, isSlogAttrConstructor(), reservedKeyViolations(), slogImportNames(), TestNoReservedSlogAttrKeys(), credentialW (+5 more)

### Community 137 - "build:server"
Cohesion: 0.67
Nodes (3): cmds, summary, build:server

### Community 138 - "package"
Cohesion: 0.67
Nodes (3): cmds, summary, package

### Community 139 - "run"
Cohesion: 0.67
Nodes (3): cmds, summary, run

### Community 140 - "run:server"
Cohesion: 0.67
Nodes (3): cmds, summary, run:server

### Community 141 - "setup:docker"
Cohesion: 0.67
Nodes (3): cmds, summary, setup:docker

### Community 143 - "gatedSink"
Cohesion: 0.27
Nodes (4): gatedSink, newEventBuffer(), newGatedSink(), TestRunEventsFinalDrainIncludesSpill()

### Community 144 - "audio-purity"
Cohesion: 0.67
Nodes (3): deny, files, audio-purity

### Community 145 - "settings-app-boundaries"
Cohesion: 0.67
Nodes (3): settings-app-boundaries, deny, files

### Community 146 - "context.Context"
Cohesion: 0.04
Nodes (29): writeFileAtomic(), DefaultModelPatch, echoCancellerSnapshot, fakeArbiter, fakePreferences, fakeProfileStore, GenerationParamsPatch, e2ePrefs (+21 more)

### Community 147 - "Kind"
Cohesion: 0.22
Nodes (10): Kind, UsageKind, usageKindFromConversation(), Option, NewService(), floatPtr(), TestServiceRecord(), TestServiceRecordValidationAndRepoError() (+2 more)

### Community 148 - "monitor_test.go"
Cohesion: 0.16
Nodes (18): TestBargeInPreferredErrorKeepsLastValue(), TestNewServiceRejectsNonPositiveMicLevelInterval(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelsBypassEventBufferAndSpool(), TestMicMonitorEnableDisableTransitions(), TestMicMonitorOwnStream(), TestMicMonitorPendingOpenHandedOverToEnableMic() (+10 more)

### Community 149 - ".TranscriptReady"
Cohesion: 0.27
Nodes (13): Transcript, NewTranscript(), TestNewTranscript(), arbitratingSession(), bargeInCapturingSession(), bargeInTranscribingSession(), testSegment(), testTranscript() (+5 more)

### Community 150 - "newTestCaptureStream"
Cohesion: 0.29
Nodes (11): captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames(), TestCaptureStreamFramePoolIsBoundedAndRecycles(), TestCaptureStreamQueueCapacityIsEight(), TestCaptureStreamReadAfterCloseIgnoresBufferedFrames() (+3 more)

### Community 151 - "logfile.go"
Cohesion: 0.19
Nodes (9): findNextNewline(), isTransientOpenError(), lastLineBoundary(), normalizeSinceBytes(), normalizeTailLimits(), readTailLines(), splitLines(), SinceResult (+1 more)

### Community 152 - "cancelThenEOFStream"
Cohesion: 0.17
Nodes (3): cancelThenEOFStream, timedStep, timedStream

### Community 153 - "DialogueSummary"
Cohesion: 0.14
Nodes (14): CostSummary, DialogueSummary, OverallTotals, ProfileTotals, TokenUsage, costSummaryDTO(), NewUsageService(), toDialogueUsageDTO() (+6 more)

### Community 154 - "JournalBounds"
Cohesion: 0.24
Nodes (5): fakeJournalOpener, clampJournalBounds(), TestClampJournalBounds(), TestJournalServiceOpenJournal(), JournalBounds

### Community 155 - "Reader"
Cohesion: 0.26
Nodes (4): TestReaderStatAndPath(), FileStat, generationEntry, Reader

### Community 156 - "loadVoiceService"
Cohesion: 0.29
Nodes (4): loadVoiceService(), normalizeAudioDevice(), voiceBindingsAvailable(), voiceCall()

### Community 157 - "EncodeWAVPCM16"
Cohesion: 0.20
Nodes (9): buildMultipart(), Config, normalizeLanguage(), resolveLanguage(), validSampleRate(), EncodeWAVPCM16(), quantizePCM16(), TestEncodeWAVErrors() (+1 more)

### Community 158 - "Record"
Cohesion: 0.19
Nodes (12): fromUsageRecordRow(), fakeRepo, recordingUsageRepo, Outcome, Record, Pricing, estimateCost(), NewRecord() (+4 more)

### Community 160 - "domain/usage_test.go"
Cohesion: 0.21
Nodes (14): CostBreakdown, allocateCostBreakdown(), MessageCosts(), recordCostBreakdown(), baseRecord(), floatPtr(), int64Ptr(), TestMessageCosts() (+6 more)

### Community 163 - ".AttachMainWindow"
Cohesion: 0.29
Nodes (3): fakeMainWindow, journalMainWindow, wailsMainWindow

### Community 164 - "DialogueEvent"
Cohesion: 0.11
Nodes (7): countingDialogueStream, fakeReplyStream, replyOrErr, sequenceReplyStream, trackingReplyStream, e2eDialogueStream, DialogueEvent

### Community 165 - ".SpeechEnded"
Cohesion: 0.38
Nodes (5): SpeechSegment, SpeechSegmentCaptured, NewSpeechSegment(), TestNewSpeechSegment(), TestVoiceSessionEventPayloads()

### Community 166 - "normalizeJournalTail"
Cohesion: 0.33
Nodes (5): nonNegativeNumberOr(), normalizeJournalBatch(), normalizeJournalSource(), normalizeJournalTail(), stringArrayOf()

### Community 167 - "eventRecordingStore"
Cohesion: 0.40
Nodes (3): eventRecordingStore, AssistantReplyFailed, resetFailedEvents()

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

### Community 173 - ".InterruptionDecided"
Cohesion: 0.60
Nodes (3): InterruptionDecision, normalizeArbiterResult(), decisionTarget()

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `ADR-0006`, `github.com/lynvael/Lily`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 587 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **20 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `turnState`, `time.Time`, `Profile`, `VoiceBackend`, `go_pkg_time`, `newVoiceBackend`, `fakePlaybackStream`, `TestAECEndToEndWithRealAdapter`, `time.Duration`, `sync.Once`, `ReferenceRing`, `AudioDevices`, `frameQueue`, `eventBuffer`, `context.CancelFunc`, `DialogueStream`, `capturePipeline`, `VoiceSession`, `context.Context`, `DialogueEvent`?**
  _High betweenness centrality (0.025) - this node is a cross-community bridge._
- **What connects `CGO_ENABLED`, `ADR-0006`, `github.com/lynvael/Lily` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.053069420539300055 - nodes in this community are weakly interconnected._
- **Why does `eventBuffer` connect `eventBuffer` to `Service`, `go_pkg_time`, `time.Duration`, `EventSink`, `context.CancelFunc`, `EventSink`, `gatedSink`, `DialogueEvent`?**
  _High betweenness centrality (0.015) - this node is a cross-community bridge._
- **Should `voice/ports/ports.go` be split into smaller, more focused modules?**
  _Cohesion score 0.08801791713325868 - nodes in this community are weakly interconnected._
- **Why does `gatedSink` connect `gatedSink` to `go_pkg_time`, `.Emit`, `sync.Once`, `recordingSink`, `VoiceConversationCreatedEvent`, `DialogueEvent`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `time.Time` be split into smaller, more focused modules?**
  _Cohesion score 0.08085317460317461 - nodes in this community are weakly interconnected._