# Graph Report - Lily  (2026-12-26)

## Corpus Check
- 346 files · ~418,650 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 5235 nodes · 20763 edges · 175 communities (161 shown, 14 thin omitted)
- Extraction: 79% EXTRACTED · 21% INFERRED · 0% AMBIGUOUS · INFERRED: 4289 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `a87dc50f`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice/ports/ports.go
- context.Context
- ReplyStats
- ProfileID
- Profile
- mockBackend.ts
- llm/openai/openai_test.go
- createWailsBackend
- settings/app/service_test.go
- wailsBackend.ts
- testing.T
- MessageID
- newVoiceBackend
- mockBackend.ts
- fakeSTTFactory
- setupWithOptions
- Service
- recordingSink
- collect
- .waitFor
- EngineType
- Conversation
- sync.Mutex
- journalStream.ts
- conversation/app/service_test.go
- voice/app/fakes_test.go
- package.json
- go_pkg_github_com_stretchr_testify_require
- logging_test.go
- config/config_test.go
- VoiceSessionID
- GenerationParams
- New
- db_test.go
- Backend
- speexdsp_cgo_test.go
- fakeSettingsBackend
- .disableMic
- fakePlaybackStream
- sync.Mutex
- NewSegmenter
- journalFormat.ts
- journalParse.ts
- New
- go_pkg_context
- with
- dto.go
- newSampleQueue
- App.tsx
- fakeCaptureStream
- backend.ts
- Service
- New
- time.Duration
- planRequestBudget
- SynthesizeRequest
- ProfileCatalog
- speexdsp/config.go
- JournalApp.tsx
- newTestDB
- setupWindowed
- requireORT
- testEnv
- malgo/adapter.go
- buildModel
- .OpenCapture
- sync.Once
- align_test.go
- align.go
- DialogueStream
- sequenceSink
- .OnClosing
- NoiseSuppression
- ReferenceRing
- controlledReplyStream
- chart.tsx
- go_pkg_context
- EventSink
- EventSink
- compilerOptions
- isRecord
- NewJournalService
- newTestCaptureStream
- eventBuffer
- usage/app/service.go
- journalWindowHandle
- sentence.go
- logfile_test.go
- statsFormat.ts
- ChatChunk
- components.json
- VoiceReplyDoneEvent
- wailsJournalHost
- journalAdapter
- voice_session_test.go
- capturePipeline
- listDevices
- fakePreferences
- updates
- playbackStream
- SpeechUsageEntry
- Service
- TestPhraseQueueBackpressure
- AudioChunk
- build.sh
- ToPlayback
- .enableMic
- journalStream.ts
- e2eSink
- VoiceSession
- vars
- tasks
- NewConversationID
- Pricing
- arbiter.go
- .golangci.yml
- task
- DecodeWAV
- SettingsServiceModule
- rules
- exclusions
- includes
- Summarize
- linters
- VoiceReplyFailedEvent
- fetch:onnxruntime
- vite-env.d.ts
- conversation-boundaries
- conversation-domain-isolation
- domain-purity
- engines-purity
- platform-purity
- .TranscriptReady
- ParsedJournalLine
- go_pkg_context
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
- usageAdapter
- newTestEnv
- TestAECEndToEndWithRealAdapter
- StatsResizeHandle
- net/http.Response
- TestReplyStreamCancelWhileEmitBlocked
- DialogueSummary
- JournalBounds
- Kind
- segmentLevel
- Record
- domain/usage_test.go
- VoiceReplyDeltaEvent
- normalizeJournalTail
- fakeDialogue
- loadVoiceService
- ReplyEvent
- NewService
- usage-boundaries
- voice-boundaries
- .PullEvents
- loadChatService
- VoiceServiceModule
- .PushRender
- .InterruptionDecided

## God Nodes (most connected - your core abstractions)
1. `Service` - 128 edges
2. `newTestEnv()` - 126 edges
3. `ProfileID` - 123 edges
4. `MockBackend` - 86 edges
5. `ConversationID` - 74 edges
6. `Conversation` - 70 edges
7. `createConversation()` - 62 edges
8. `Settings` - 61 edges
9. `Profile` - 58 edges
10. `SettingsScreen()` - 58 edges

## Surprising Connections (you probably didn't know these)
- `suppressionFor()` --references--> `NoiseSuppression`  [EXTRACTED]
  adapters/aec/speexdsp/config.go → internal/voice/ports/echo.go
- `TestAECEndToEndWithRealAdapter()` --calls--> `NewFactory()`  [EXTRACTED]
  internal/bootstrap/aec_e2e_test.go → adapters/aec/speexdsp/config.go
- `newVoiceBackend()` --calls--> `NewFactory()`  [EXTRACTED]
  internal/bootstrap/voice_cgo.go → adapters/aec/speexdsp/config.go
- `runCanceller()` --references--> `EchoOptions`  [EXTRACTED]
  adapters/aec/speexdsp/fixture_cgo_test.go → internal/voice/ports/echo.go
- `runCanceller()` --references--> `EchoStats`  [EXTRACTED]
  adapters/aec/speexdsp/fixture_cgo_test.go → internal/voice/ports/echo.go

## Import Cycles
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/idle_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/idle_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/idle_test.go`
- 2-file cycle: `adapters/arbiter/decision/arbiter_test.go -> adapters/arbiter/decision/context_window_test.go -> adapters/arbiter/decision/arbiter_test.go`
- 2-file cycle: `adapters/settings/file/profiles_test.go -> adapters/settings/file/store_test.go -> adapters/settings/file/profiles_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/stream_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/stream_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/ui/journal_service_test.go -> internal/ui/services_test.go -> internal/ui/journal_service_test.go`
- 2-file cycle: `internal/ui/journal_service_test.go -> internal/ui/profiles_service_test.go -> internal/ui/journal_service_test.go`

## Communities (175 total, 14 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.04
Nodes (108): Button(), buttonVariants, Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle() (+100 more)

### Community 1 - "voice/ports/ports.go"
Cohesion: 0.10
Nodes (39): floatPtr(), paramSpecs(), paramsFromDomain(), paramSpecs(), floatSpecPtr(), paramSpecs(), TestValidateProfile(), validOmnivoiceProfile() (+31 more)

### Community 2 - "context.Context"
Cohesion: 0.06
Nodes (23): fakeEngineCatalog, fakeSecretStore, ProfileInUseError, ProfileUsage, fakeEngineCatalog, fakeSecretStore, profileLookup, registryFactory (+15 more)

### Community 3 - "ReplyStats"
Cohesion: 0.10
Nodes (26): getConversation(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps(), loadMessageStats(), restoreMessageStats(), statsStepDuration() (+18 more)

### Community 4 - "ProfileID"
Cohesion: 0.13
Nodes (16): fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory, ProfileID, TestModelProfileValidate() (+8 more)

### Community 5 - "Profile"
Cohesion: 0.06
Nodes (42): LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), STTDescriptor(), TestSTTDescriptor() (+34 more)

### Community 6 - "mockBackend.ts"
Cohesion: 0.04
Nodes (41): JournalSinceRequest, JournalTailRequest, ModelRef, TokenStats, DEFAULT_MAX_TOKENS, DEFAULT_NOISE_SUPPRESSION, DEFAULT_NOISE_SUPPRESSION_DB, DEFAULT_TTS_PHRASE_LIMIT_RUNES (+33 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.07
Nodes (61): buildRequestBody(), Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler() (+53 more)

### Community 8 - "createWailsBackend"
Cohesion: 0.08
Nodes (7): createWailsBackend(), loadSettingsService(), normalizeProfile(), normalizeProfilesSnapshot(), normalizeSecretStatus(), normalizeSettings(), settingsCall()

### Community 9 - "settings/app/service_test.go"
Cohesion: 0.05
Nodes (85): sampleSettings(), TestStoreSaveCreatesDirectory(), TestStoreSaveLoadRoundTrip(), TestStoreSaveOverwrites(), testService, Settings, newUsageAdapter(), newUsageAdapterFixture() (+77 more)

### Community 10 - "wailsBackend.ts"
Cohesion: 0.07
Nodes (35): AudioDevice, EngineCapabilities, InterruptionDecision, ReplyStepStats, ToolCallStats, chatServiceModules, ConversationCreatedPayload, firstLoader() (+27 more)

### Community 11 - "testing.T"
Cohesion: 0.05
Nodes (64): TestDefaultPrompts(), NewProfileStore(), sampleCatalog(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles() (+56 more)

### Community 12 - "MessageID"
Cohesion: 0.09
Nodes (26): parseRole(), parseStatus(), restoreMessage(), AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyStarted, ConversationCreated, Message (+18 more)

### Community 13 - "newVoiceBackend"
Cohesion: 0.05
Nodes (31): TestEnvironmentCloseIsIdempotent(), TestEnvironmentInitializeIsIdempotent(), TestMain(), CloseEnvironment(), Initialize(), fakeAudioDevices, VoiceStatus, unavailableVoiceBackend (+23 more)

### Community 14 - "mockBackend.ts"
Cohesion: 0.04
Nodes (22): ProfileFormProps, Conversation, ConversationSummary, EngineProfile, ProfileInput, ProfilesSnapshot, SecretStatus, contextFromMessages() (+14 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.12
Nodes (9): blockingChatStream, fakeSTTFactory, fakeTranscriber, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest (+1 more)

### Community 16 - "setupWithOptions"
Cohesion: 0.28
Nodes (17): testClock, Option, setupWithOptions(), WithClock(), WithLogger(), WithUsageRecorder(), newTestClock(), terminalEvent() (+9 more)

### Community 17 - "Service"
Cohesion: 0.10
Nodes (9): enableState, generation, micMonitorMode, micMonitorRun, micMonitorState, openedCapture, microphoneUnavailable(), micLevelSmooth() (+1 more)

### Community 19 - "collect"
Cohesion: 0.30
Nodes (23): ToolRegistry, newRequestsRecorder(), scriptedToolCallChunk(), TestSendMessageContextBudgetDropsTools(), TestSendMessageContextBudgetToolLoopTransientTail(), collect(), kinds(), TestSendMessageToolDefinitions() (+15 more)

### Community 20 - ".waitFor"
Cohesion: 0.21
Nodes (49): fakeMessage, transcriptScript, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply() (+41 more)

### Community 21 - "EngineType"
Cohesion: 0.14
Nodes (19): degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend(), TestProfilesServiceCreateProfile(), TestProfilesServiceCreateProfileErrors(), TestProfilesServiceCreateProfileKeylessDerivedStatus() (+11 more)

### Community 22 - "Conversation"
Cohesion: 0.10
Nodes (28): syncMessages(), upsertConversation(), syncMessageStats(), memStore, toolCallAccumulator, Conversation, cloneDialogueConversation(), copyConversation() (+20 more)

### Community 23 - "sync.Mutex"
Cohesion: 0.16
Nodes (8): eventRecordingStore, recordedUsageCall, recordingUsageRecorder, AssistantReplyFailed, resetFailedEvents(), fakeEmitter, panicOnceEmitter, recordedEvent

### Community 24 - "journalStream.ts"
Cohesion: 0.12
Nodes (16): formatClockTime(), JOURNAL_BACKFILL_CHUNK_BYTES, JOURNAL_LIVE_CHUNK_BYTES, JOURNAL_PARSE_SLICE_LINES, JOURNAL_PAUSE_MAX_BYTES, JOURNAL_POLL_INTERVAL_MS, JOURNAL_POLL_MAX_BACKOFF_MS, JOURNAL_SNAPSHOT_POLL_INTERVAL_MS (+8 more)

### Community 25 - "conversation/app/service_test.go"
Cohesion: 0.20
Nodes (26): createConversation(), fixedTestTime(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation() (+18 more)

### Community 26 - "voice/app/fakes_test.go"
Cohesion: 0.25
Nodes (11): Params, parseParams(), callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), TestModelFileChecksum(), TestResolveModelPath() (+3 more)

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (41): devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5, @tailwindcss/vite@^4.3.5 (+33 more)

### Community 28 - "go_pkg_github_com_stretchr_testify_require"
Cohesion: 0.08
Nodes (43): derefInt(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), hasRejectionPhrase(), mapBadRequestError(), mapStatusError(), rejectsStreamOptions() (+35 more)

### Community 29 - "logging_test.go"
Cohesion: 0.05
Nodes (48): capturedLogRecord, captureLogHandler, lockedBuffer, ExcludeMessages(), decodeBufferRecords(), newJSONBufferLogger(), TestExcludeMessages(), TestExcludeMessagesDelegatesLevelControl() (+40 more)

### Community 30 - "config/config_test.go"
Cohesion: 0.08
Nodes (39): Config, scalarConfig, staticProvider, writeFileAtomic(), ConfigFilePath(), DefaultConfigDir(), EnvFilePath(), envLogLevel() (+31 more)

### Community 31 - "VoiceSessionID"
Cohesion: 0.05
Nodes (28): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+20 more)

### Community 32 - "GenerationParams"
Cohesion: 0.12
Nodes (18): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, GenerationParams, ModelProfile, testProfile(), TestGenerationParamsValidate() (+10 more)

### Community 33 - "New"
Cohesion: 0.11
Nodes (56): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), NewSynthesizer(), normalizeLanguage(), normalizeParams(), parseParams() (+48 more)

### Community 34 - "db_test.go"
Cohesion: 0.13
Nodes (27): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), tableCount(), TestMigrateDownAndUpAgain() (+19 more)

### Community 36 - "speexdsp_cgo_test.go"
Cohesion: 0.16
Nodes (26): defaultConfig(), NewFactory(), TestFactoryDefaults(), TestNewRequestValidation(), benchmarkSignal(), erleDB(), rms(), rmsDB() (+18 more)

### Community 37 - "fakeSettingsBackend"
Cohesion: 0.06
Nodes (14): DefaultModelPatch, GenerationParamsPatch, TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError() (+6 more)

### Community 38 - ".disableMic"
Cohesion: 0.15
Nodes (22): fakeEchoCanceller, fakeEchoFactory, fakeVADFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe() (+14 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (16): fakeAudioOutput, fakePlaybackStream, playbackReference, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream() (+8 more)

### Community 40 - "sync.Mutex"
Cohesion: 0.18
Nodes (7): VoiceConversationCreatedEvent, VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 41 - "NewSegmenter"
Cohesion: 0.13
Nodes (20): ProcessResult, Segment, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), NewSegmenter() (+12 more)

### Community 42 - "journalFormat.ts"
Cohesion: 0.04
Nodes (76): isRecordingLevel(), isShowFilter(), JournalControlsProps, copyTextToClipboard(), JournalDetail(), JournalDetailProps, JournalFooter(), JournalFooterProps (+68 more)

### Community 43 - "journalParse.ts"
Cohesion: 0.24
Nodes (14): formatDetailTime(), formatRowClock(), JournalAttr, JournalLevel, JournalRawLine, JournalRecordLine, localDateKey(), pad2() (+6 more)

### Community 44 - "New"
Cohesion: 0.12
Nodes (33): buildMultipart(), Config, Option, Params, TestRequestTimeoutConfiguration(), New(), NewTranscriber(), normalizeLanguage() (+25 more)

### Community 45 - "go_pkg_context"
Cohesion: 0.25
Nodes (10): contextAwareStream, createConversationResult, ContextWindowReporter, ptr(), TestUpdateDefaultModelArgsJSONContract(), conversationRow, messageUpsert, statsStepJSON (+2 more)

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (39): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+31 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.19
Nodes (18): decodePlaybackF32(), TestPlaybackSourceFillNoAllocs(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext() (+10 more)

### Community 49 - "App.tsx"
Cohesion: 0.12
Nodes (26): AppSidebar(), NAV_ITEMS, ThemeToggle(), ChatScreen(), StatsPanel, StreamingIndicator(), Composer(), onKeyDown() (+18 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.13
Nodes (9): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest (+1 more)

### Community 51 - "backend.ts"
Cohesion: 0.04
Nodes (71): ADR-0006, react-dom@^19.3.1, App(), handleOpenJournal(), root, rootElement, ConversationList(), MessageBubble() (+63 more)

### Community 52 - "Service"
Cohesion: 0.09
Nodes (9): captureAttempt, ensurePlaybackResult, pendingToolCall, sttResult, turnFailure, turnState, Service, errorText() (+1 more)

### Community 53 - "New"
Cohesion: 0.11
Nodes (33): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest() (+25 more)

### Community 54 - "time.Duration"
Cohesion: 0.15
Nodes (15): config, config, config, serviceOptions, config, DecisionModel, BuildDeps, ReferenceRingCapacity() (+7 more)

### Community 55 - "planRequestBudget"
Cohesion: 0.07
Nodes (41): AppTool, createConversationTool, fakeTool, memTool, overlayRegistry, requestBudget, toolExec, toolRegistry (+33 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.12
Nodes (11): newClipStream(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, newFakeTTSFactory(), clipStream, AudioClip (+3 more)

### Community 57 - "ProfileCatalog"
Cohesion: 0.08
Nodes (27): fakeProfileStore, fakeProfileStore, fakeSettingsStore, EngineProfile, ProfileCatalog, ProfileStore, pricedCatalog(), baseBootstrapCatalog() (+19 more)

### Community 58 - "speexdsp/config.go"
Cohesion: 0.35
Nodes (12): suppressionFor(), TestFactoryConfigValidation(), TestSuppressionMapping(), WithDenoise(), WithEchoSuppress(), WithFilterMs(), WithGuardMs(), WithNoiseSuppress() (+4 more)

### Community 59 - "JournalApp.tsx"
Cohesion: 0.10
Nodes (24): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, recharts@^3.11.3, @wailsio/runtime@3.1.0 (+16 more)

### Community 60 - "newTestDB"
Cohesion: 0.24
Nodes (35): NewConversationRepository(), assertConversationStored(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage() (+27 more)

### Community 61 - "setupWindowed"
Cohesion: 0.31
Nodes (9): compactProfile(), populateOldUnit(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetFailsBeforeStream(), TestSendMessageContextBudgetSystemPromptTooLarge() (+1 more)

### Community 62 - "requireORT"
Cohesion: 0.09
Nodes (23): NewFactory(), cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames() (+15 more)

### Community 63 - "testEnv"
Cohesion: 0.16
Nodes (17): testEnv, TestCaptureBufferDropsFramesAndCountsLoss(), TestBargeInFalseDropsFramesDuringSpeaking(), defaultSamples(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelsBypassEventBufferAndSpool(), TestMicMonitorEnableDisableTransitions() (+9 more)

### Community 64 - "malgo/adapter.go"
Cohesion: 0.27
Nodes (9): Dependencies, voiceDependencies, UsageRecorder, AudioDeviceLister, AudioInput, AudioOutput, Dialogue, SynthesizerFactory (+1 more)

### Community 65 - "buildModel"
Cohesion: 0.06
Nodes (78): contextWindow(), New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions() (+70 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.11
Nodes (15): newSSEStream(), newPCMStream(), blockingBody, IdleTimeoutReader, RequestError(), TestRequestError(), NewIdleTimeoutReader(), newBlockingBody() (+7 more)

### Community 68 - "align_test.go"
Cohesion: 0.38
Nodes (21): newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband(), TestAlignerIgnoresUncorrelatedInput() (+13 more)

### Community 69 - "align.go"
Cohesion: 0.16
Nodes (15): absInt(), correlationAt(), defaultAlignConfig(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration() (+7 more)

### Community 70 - "DialogueStream"
Cohesion: 0.20
Nodes (6): hookDialogue, e2eDialogue, formatConversationContext(), drainReplyStream(), DialogueMessage, DialogueStream

### Community 72 - ".OnClosing"
Cohesion: 0.29
Nodes (3): fakeMainWindow, journalMainWindow, wailsMainWindow

### Community 73 - "NoiseSuppression"
Cohesion: 0.10
Nodes (6): EchoCanceller, EchoCancellerFactory, EchoOptions, EchoStats, VoiceActivityDetector, Canceller

### Community 74 - "ReferenceRing"
Cohesion: 0.16
Nodes (16): captureEchoStage, ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate() (+8 more)

### Community 75 - "controlledReplyStream"
Cohesion: 0.26
Nodes (7): controlledReplyStream, turnFailureKind, newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestReplyEventsEmptyAndFailed(), ArbiterDecision

### Community 76 - "chart.tsx"
Cohesion: 0.25
Nodes (10): ChartContext, ChartContextProps, ChartLegendContent(), ChartStyle(), ChartTooltipContent(), getPayloadConfigFromPayload(), INITIAL_DIMENSION, THEMES (+2 more)

### Community 77 - "go_pkg_context"
Cohesion: 0.15
Nodes (13): echoMicTaps(), MicLevelSink, splitterWrite, voiceEventEnvelope, decisionTokens(), decodeEventData(), isClosingRune(), isTerminator() (+5 more)

### Community 78 - "EventSink"
Cohesion: 0.14
Nodes (10): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction() (+2 more)

### Community 79 - "EventSink"
Cohesion: 0.17
Nodes (11): NewEventSpool(), newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), TestEventSpoolPersistsAcrossReopen(), prepareVoiceEventSpool() (+3 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 81 - "isRecord"
Cohesion: 0.35
Nodes (17): emptyOverallUsage(), isRecord(), normalizeContext(), normalizeCostBreakdown(), normalizeCostSummary(), normalizeDialogueUsage(), normalizeMessageStats(), normalizeModelRefs() (+9 more)

### Community 82 - "NewJournalService"
Cohesion: 0.11
Nodes (14): NewJournalService(), normalizeJournalSource(), normalizeSinceBytes(), normalizeTailBytes(), normalizeTailLines(), TestJournalServiceGetJournalInfo(), TestJournalServiceOpenJournalLocation(), TestJournalServiceReadJournalSince() (+6 more)

### Community 83 - "newTestCaptureStream"
Cohesion: 0.13
Nodes (18): captureDataProc(), captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames() (+10 more)

### Community 84 - "eventBuffer"
Cohesion: 0.18
Nodes (9): eventBuffer, decodeVoiceEvent(), encodeVoiceEvent(), isPriorityEvent(), voiceEventKind(), TestVoiceEventKindsMatchUIEvents(), TestIsPriorityEvent(), TestVoiceEventCodecErrors() (+1 more)

### Community 85 - "usage/app/service.go"
Cohesion: 0.33
Nodes (8): Option, Service, NewService(), floatPtr(), TestServiceRecord(), TestServiceSummaries(), WithClock(), UsageRepository

### Community 86 - "journalWindowHandle"
Cohesion: 0.12
Nodes (13): fakeJournalWindow, fakeJournalWindows, journalScreenProvider, journalWindowHandle, journalWindowOpener, journalWindowOrchestrator, wailsJournalWindow, newJournalWindowOrchestrator() (+5 more)

### Community 87 - "sentence.go"
Cohesion: 0.24
Nodes (11): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), NewSentenceSplitter(), TestDefaultSentenceSplitterBuffersShortReply(), TestDefaultSentenceSplitterLimit(), TestSentenceSplitter() (+3 more)

### Community 88 - "logfile_test.go"
Cohesion: 0.12
Nodes (36): findNextNewline(), isTransientOpenError(), lastLineBoundary(), NewReader(), normalizeSinceBytes(), normalizeTailLimits(), readTailLines(), splitLines() (+28 more)

### Community 89 - "statsFormat.ts"
Cohesion: 0.07
Nodes (96): ChartConfig, ChartContainer(), ContextIndicator(), MessageStats(), Row(), Section(), toolValue(), ActivityCard() (+88 more)

### Community 90 - "ChatChunk"
Cohesion: 0.07
Nodes (15): mapFinishReason(), parseChunk(), blockingStream, cancelThenEOFStream, ignoreCancelStream, memStream, releaseStream, roundResult (+7 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 93 - "wailsJournalHost"
Cohesion: 0.12
Nodes (15): appEmitter, fakeJournalScreens, journalWorkArea, wailsJournalHost, main(), registerEvents(), Run(), TestRunWithCanceledContextReturnsCleanly() (+7 more)

### Community 94 - "journalAdapter"
Cohesion: 0.15
Nodes (13): journalAdapter, journalOpener, newJournalAdapter(), TestJournalAdapterGetJournalInfoWithoutReader(), TestJournalAdapterOpenJournalLocation(), TestJournalAdapterReadErrors(), fakeJournalBackend, JournalBatch (+5 more)

### Community 95 - "voice_session_test.go"
Cohesion: 0.32
Nodes (14): Event, arbitratingSession(), bargeInCapturingSession(), bargeInTranscribingSession(), eventNames(), TestInterruptionDecisionValidate(), testSegment(), testTranscript() (+6 more)

### Community 96 - "capturePipeline"
Cohesion: 0.10
Nodes (30): captureFramer, capturePipeline, Frame, Framer, Resampler, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush() (+22 more)

### Community 97 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 98 - "fakePreferences"
Cohesion: 0.06
Nodes (8): echoCancellerSnapshot, fakePreferences, e2ePrefs, settingsAudioProfiles, TestSettingsAudioProfiles(), newFakePreferences(), AudioPreferences, NoiseSuppression

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.27
Nodes (8): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), captureStream, playbackStream

### Community 101 - "SpeechUsageEntry"
Cohesion: 0.26
Nodes (7): blockingUsageRecorder, recordingVoiceUsage, decisionOutcome(), DecisionUsageEntry, SpeechUsageEntry, UsageKind, UsageOutcome

### Community 102 - "Service"
Cohesion: 0.07
Nodes (19): conversationLock, SendMessageCommand, SendUserMessagesCommand, dialogueAdapter, dialogueMemStore, ConversationID, mapDialogueError(), newDialogueMemStore() (+11 more)

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.21
Nodes (14): containsFloat(), itoa(), newCountingDialogueStream(), TestInitialVolumeAndLiveSetVolume(), TestPhraseQueueBackpressure(), Option, TestNewServiceValidation(), WithArbiterTimeout() (+6 more)

### Community 104 - "AudioChunk"
Cohesion: 0.22
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "ToPlayback"
Cohesion: 0.16
Nodes (20): PlaybackConverter, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip(), Upmix() (+12 more)

### Community 107 - ".enableMic"
Cohesion: 0.11
Nodes (30): VoiceState, TestRepeatedCyclesNoGoroutineLeak(), TestPlaybackReferenceNilWithoutAEC(), TestEventsAfterReplyTerminalAreIgnored(), TestCaptureDeviceSelection(), TestCaptureReadErrorTurnsMicOff(), TestPlaybackDeviceFallback(), TestDisableMicStates() (+22 more)

### Community 108 - "journalStream.ts"
Cohesion: 0.22
Nodes (4): initialJournalStreamState(), isMissingFileError(), JournalStream, useJournalStream()

### Community 109 - "e2eSink"
Cohesion: 0.13
Nodes (6): blockingSink, panicOnceSink, VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 110 - "VoiceSession"
Cohesion: 0.22
Nodes (12): VoiceSession, capturingSession(), listeningSession(), newSession(), speakingSession(), TestVoiceSessionInvalidTransitionMessage(), TestVoiceSessionNoSpeechDetected(), TestVoiceSessionPullEvents() (+4 more)

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "NewConversationID"
Cohesion: 0.09
Nodes (30): MessageCost, NewConversationID(), NewMessageID(), ParseConversationID(), ParseMessageID(), TestNewIDs(), TestParseIDs(), validateID() (+22 more)

### Community 114 - "Pricing"
Cohesion: 0.32
Nodes (6): Pricing, cloneFloat(), ParsePricing(), ptr(), TestParsePricing(), TestPricingIsEmptyAndClone()

### Community 115 - "arbiter.go"
Cohesion: 0.20
Nodes (17): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+9 more)

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 118 - "DecodeWAV"
Cohesion: 0.11
Nodes (23): Clip, wavChunk, wavSpec, validSampleRate(), clampSample(), decodeFloat32(), decodePCM16(), DecodeWAV() (+15 more)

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
Cohesion: 0.15
Nodes (13): costAccum, CostSummary, decodeAccum, ModelRef, OverallTotals, profileAccum, ProfileTotals, TokenUsage (+5 more)

### Community 124 - "linters"
Cohesion: 0.40
Nodes (5): linters, default, enable, settings, depguard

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

### Community 133 - ".TranscriptReady"
Cohesion: 0.29
Nodes (5): Transcript, NewTranscript(), TestNewTranscript(), TestVoiceSessionTranscriptReadyRejectsEmptyTranscript(), transcriptTarget()

### Community 134 - "ParsedJournalLine"
Cohesion: 0.38
Nodes (3): ParsedJournalLine, JournalLineItem, yieldToMain()

### Community 135 - "go_pkg_context"
Cohesion: 0.07
Nodes (18): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+10 more)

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
Nodes (3): gatedSink, newGatedSink(), TestRunEventsFinalDrainIncludesSpill()

### Community 144 - "audio-purity"
Cohesion: 0.67
Nodes (3): deny, files, audio-purity

### Community 145 - "settings-app-boundaries"
Cohesion: 0.67
Nodes (3): settings-app-boundaries, deny, files

### Community 146 - "context.Context"
Cohesion: 0.05
Nodes (41): mapReadError(), New(), newBackend(), TestNonWindowsBackendUnavailable(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef() (+33 more)

### Community 147 - "usageAdapter"
Cohesion: 0.22
Nodes (9): usageAdapter, UsageOutcome, clonePricing(), usageOutcomeFromConversation(), usageOutcomeFromVoice(), modelStepOutcome(), toolStepOutcome(), NewRecordID() (+1 more)

### Community 148 - "newTestEnv"
Cohesion: 0.12
Nodes (34): TestCaptureResampleAndDownmix(), TestVolumeWhileUnavailableAndStopIdempotent(), TestBargeInPreferredErrorKeepsLastValue(), TestBargeInToggleResetsVADAndSegmenter(), TestDefaultArbiterTimeout(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(), TestSinkPanicIsRecovered(), TestStopGateDrainsReturnedStream() (+26 more)

### Community 149 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.36
Nodes (5): e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter()

### Community 150 - "StatsResizeHandle"
Cohesion: 0.38
Nodes (4): StatsResizeHandle(), handleLostPointerCapture(), restoreBody(), stopDrag()

### Community 151 - "net/http.Response"
Cohesion: 0.14
Nodes (14): headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit(), ErrorSnippet() (+6 more)

### Community 152 - "TestReplyStreamCancelWhileEmitBlocked"
Cohesion: 0.47
Nodes (5): sendAndCollectAsync(), TestReplyStreamCancelWhileEmitBlocked(), TestReplyStreamCloseDropsNonTerminalWhenFull(), TestReplyStreamCloseWithoutReadingReleasesConversation(), waitCollected()

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 154 - "JournalBounds"
Cohesion: 0.24
Nodes (5): fakeJournalOpener, clampJournalBounds(), TestClampJournalBounds(), TestJournalServiceOpenJournal(), JournalBounds

### Community 155 - "Kind"
Cohesion: 0.40
Nodes (4): Kind, UsageKind, usageKindFromConversation(), TestServiceRecordValidationAndRepoError()

### Community 156 - "segmentLevel"
Cohesion: 0.40
Nodes (5): segmentLevel(), TestSegmentLevel(), micLevelFromSamples(), monitorSamples(), TestMicLevelFromSamples()

### Community 158 - "Record"
Cohesion: 0.20
Nodes (8): fromUsageRecordRow(), toUsageInsertRow(), fakeRepo, recordingUsageRepo, Outcome, Record, usageInsertRow, usageRecordRow

### Community 160 - "domain/usage_test.go"
Cohesion: 0.18
Nodes (19): CostBreakdown, allocateCostBreakdown(), estimateCost(), MessageCosts(), NewRecord(), recordCostBreakdown(), roundedMicros(), baseRecord() (+11 more)

### Community 162 - "normalizeJournalTail"
Cohesion: 0.21
Nodes (9): booleanOr(), nonNegativeNumberOr(), normalizeJournalBatch(), normalizeJournalInfo(), normalizeJournalSource(), normalizeJournalTail(), normalizeRecordingLevel(), normalizeRecordingLevelResult() (+1 more)

### Community 164 - "fakeDialogue"
Cohesion: 0.06
Nodes (19): controlledDialogueReply, countingDialogueStream, dialogueRequest, fakeConversation, fakeDialogue, fakeReplyStream, replyOrErr, replyRun (+11 more)

### Community 165 - "loadVoiceService"
Cohesion: 0.29
Nodes (4): loadVoiceService(), normalizeAudioDevice(), voiceBindingsAvailable(), voiceCall()

### Community 166 - "ReplyEvent"
Cohesion: 0.21
Nodes (6): ReplyEvent, ReplyEventKind, replyStream, newReplyStream(), scriptedReplyStream, signalingReplyStream

### Community 167 - "NewService"
Cohesion: 0.42
Nodes (8): newFakeStore(), seedConversation(), TestRecoverInterruptedGenerations(), TestRecoverInterruptedGenerationsErrors(), NewService(), TestSendMessageDirective(), TestSendMessageErrors(), TestToolRegistryCreatedOnce()

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

### Community 173 - ".PullEvents"
Cohesion: 0.29
Nodes (6): SpeechSegment, SpeechSegmentCaptured, NewSpeechSegment(), TestNewSpeechSegment(), TestVoiceSessionEventPayloads(), TestVoiceSessionSpeechEndedRejectsInvalidSegment()

### Community 174 - "loadChatService"
Cohesion: 0.25
Nodes (3): loadChatService(), normalizeConversation(), normalizeMessage()

### Community 186 - ".PushRender"
Cohesion: 0.33
Nodes (3): countingReference, recordingReference, RenderReference

### Community 187 - ".InterruptionDecided"
Cohesion: 0.53
Nodes (4): InterruptionDecision, normalizeArbiterResult(), decisionTarget(), TestVoiceSessionInterruptionDecidedRejectsInvalidDecision()

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 598 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **14 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `context.Context`, `ProfileID`, `Profile`, `MessageID`, `newVoiceBackend`, `fakeSTTFactory`, `Service`, `sync.Mutex`, `voice/app/fakes_test.go`, `VoiceSessionID`, `fakePlaybackStream`, `NewSegmenter`, `time.Duration`, `malgo/adapter.go`, `buildModel`, `ReferenceRing`, `go_pkg_context`, `newTestCaptureStream`, `eventBuffer`, `sentence.go`, `capturePipeline`, `VoiceSession`, `gatedSink`?**
  _High betweenness centrality (0.016) - this node is a cross-community bridge._
- **Are the 115 inferred relationships involving `newTestEnv()` (e.g. with `TestCaptureBufferDropsFramesAndCountsLoss()` and `TestCaptureResampleAndDownmix()`) actually correct?**
  _`newTestEnv()` has 115 INFERRED edges - model-reasoned connections that need verification._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.03773091669571279 - nodes in this community are weakly interconnected._
- **Why does `testEnv` connect `testEnv` to `ProfileID`, `testing.T`, `newVoiceBackend`, `fakeSTTFactory`, `recordingSink`, `.waitFor`, `voice/app/fakes_test.go`, `.disableMic`, `fakePlaybackStream`, `fakeCaptureStream`, `SynthesizeRequest`, `malgo/adapter.go`, `buildModel`, `NoiseSuppression`, `controlledReplyStream`, `EventSink`, `fakePreferences`, `.enableMic`, `newTestEnv`, `fakeDialogue`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `voice/ports/ports.go` be split into smaller, more focused modules?**
  _Cohesion score 0.0951727293525509 - nodes in this community are weakly interconnected._
- **Why does `recordingSink` connect `recordingSink` to `sync.Mutex`, `voice/app/fakes_test.go`, `sync.Mutex`, `testEnv`, `EventSink`, `VoiceReplyDoneEvent`, `.enableMic`, `e2eSink`, `VoiceReplyFailedEvent`, `VoiceReplyDeltaEvent`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._