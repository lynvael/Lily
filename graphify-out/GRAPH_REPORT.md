# Graph Report - Lily  (2026-12-26)

## Corpus Check
- 345 files · ~408,231 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 5189 nodes · 20584 edges · 184 communities (164 shown, 20 thin omitted)
- Extraction: 80% EXTRACTED · 20% INFERRED · 0% AMBIGUOUS · INFERRED: 4149 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `852128ee`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice/ports/ports.go
- turnState
- ReplyStats
- ProfileID
- backend.ts
- aec_e2e_test.go
- llm/openai/openai_test.go
- createWailsBackend
- Settings
- wailsBackend.ts
- testing.T
- Run
- unavailableVoiceBackend
- MockBackend
- fakeSTTFactory
- adapter_test.go
- Service
- .enableMic
- newTestEnv
- .waitFor
- EngineType
- Profile
- ConversationID
- logging_test.go
- context.CancelFunc
- go_pkg_context
- package.json
- go_pkg_github_com_stretchr_testify_require
- Service
- config/config_test.go
- VoiceSessionID
- ChatChunk
- New
- .Get
- Backend
- speexdsp_cgo_test.go
- fakePreferences
- .disableMic
- fakePlaybackStream
- sync.Mutex
- NewSegmenter
- journalFormat.ts
- newFixture
- New
- go_pkg_context
- with
- dto.go
- newSampleQueue
- Button
- fakeCaptureStream
- captureLogHandler
- DialogueStream
- New
- time.Duration
- DefaultGenerationParams
- SynthesizeRequest
- JournalStream
- fakeDecisionModel
- JournalApp.tsx
- newTestDB
- ChatRequest
- VoiceBackend
- detector_test.go
- Dependencies
- model_test.go
- .OpenCapture
- sync.Once
- AudioChunk
- VoiceActivityDetector
- net/http.Response
- recordingSink
- Service
- GenerationParams
- ReferenceRing
- usageAdapter
- setupWithOptions
- isRecord
- EventSink
- EventSink
- compilerOptions
- ArbiterConfig
- NewJournalService
- frameQueue
- eventBuffer
- fakeSettingsBackend
- .Open
- sentence.go
- logfile_test.go
- statsFormat.ts
- conversation/app/service_test.go
- components.json
- newVoiceBackend
- testEnv
- journalAdapter
- voice_session_test.go
- testSignal
- VoiceServiceModule
- ReplyEvent
- updates
- playbackStream
- newTestService
- TestAECEndToEndWithRealAdapter
- TestPhraseQueueBackpressure
- sequenceSink
- build.sh
- capturePipeline
- listDevices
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
- normalizeJournalTail
- SettingsServiceModule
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
- ModelProfile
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
- usage/app/service.go
- monitor_test.go
- testTranscript
- newTestCaptureStream
- .publish
- estimateTokens
- DialogueSummary
- JournalBounds
- .executeTool
- AppTool
- blockingSink
- Record
- .Get
- domain/usage_test.go
- blockingSink
- NewPlaybackConverter
- .AttachMainWindow
- sync.Mutex
- .SpeechEnded
- chart.tsx
- toolCallAccumulator
- usage-boundaries
- voice-boundaries
- .TranscriptReady
- loadVoiceService
- SettingsUpdated
- requireSamples
- AudioDevices
- DecisionModel
- fakeVADFactory
- ChatServiceModule
- rotatingWriter
- toUsageInsertRow
- normalizeProfile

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
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/idle_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/idle_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/idle_test.go`
- 2-file cycle: `internal/ui/profiles_service_test.go -> internal/ui/services_test.go -> internal/ui/profiles_service_test.go`
- 2-file cycle: `internal/ui/profiles_service_test.go -> internal/ui/voice_service_test.go -> internal/ui/profiles_service_test.go`

## Communities (184 total, 20 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.04
Nodes (96): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+88 more)

### Community 1 - "voice/ports/ports.go"
Cohesion: 0.10
Nodes (38): floatPtr(), paramSpecs(), parseContextWindow(), parseStreamError(), scalarString(), paramsFromDomain(), paramSpecs(), floatSpecPtr() (+30 more)

### Community 2 - "turnState"
Cohesion: 0.28
Nodes (4): turnFailure, turnState, errorText(), replyFailureText()

### Community 3 - "ReplyStats"
Cohesion: 0.07
Nodes (39): getConversation(), parseRole(), parseStatus(), restoreMessage(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps() (+31 more)

### Community 4 - "ProfileID"
Cohesion: 0.16
Nodes (13): fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory, ProfileID, TestProfileJSONIgnoresLegacySecretRef() (+5 more)

### Community 5 - "backend.ts"
Cohesion: 0.03
Nodes (85): ADR-0006, zustand@^5.1.1, root, rootElement, MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp() (+77 more)

### Community 6 - "aec_e2e_test.go"
Cohesion: 0.17
Nodes (25): Params, parseParams(), Params, parseParams(), callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom() (+17 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.13
Nodes (48): Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler(), TestCloseIdempotent() (+40 more)

### Community 8 - "createWailsBackend"
Cohesion: 0.08
Nodes (8): createWailsBackend(), loadChatService(), loadSettingsService(), normalizeConversation(), normalizeMessage(), normalizeSecretStatus(), normalizeSettings(), settingsCall()

### Community 9 - "Settings"
Cohesion: 0.11
Nodes (29): Settings, cleanupMissingReferences(), TestServiceDeleteProfileInUse(), TestServiceSaveErrorPreservesState(), TestServiceUpdateVoiceSettings(), TestServiceUpdateVoiceSettingsSaveError(), TestServiceUpdateVoiceSettingsValidation(), Event (+21 more)

### Community 10 - "wailsBackend.ts"
Cohesion: 0.06
Nodes (36): AudioDevice, CostBreakdown, EngineCapabilities, InterruptionDecision, ReplyStepStats, ToolCallStats, chatServiceModules, ConversationCreatedPayload (+28 more)

### Community 11 - "testing.T"
Cohesion: 0.04
Nodes (75): TestDefaultPrompts(), NewProfileStore(), sampleCatalog(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles() (+67 more)

### Community 12 - "Run"
Cohesion: 0.06
Nodes (44): DecisionDescriptor(), floatPtr(), TestDecisionDescriptor(), LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), New(), TestStoreSaveCreatesDirectory() (+36 more)

### Community 13 - "unavailableVoiceBackend"
Cohesion: 0.14
Nodes (4): VoiceStatus, unavailableVoiceBackend, TestUnavailableVoiceBackend(), fakeVoiceBackend

### Community 14 - "MockBackend"
Cohesion: 0.05
Nodes (23): JournalStreamOptions, Conversation, EngineProfile, JournalBatch, JournalSource, JournalTail, ProfileInput, ProfilesSnapshot (+15 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.15
Nodes (8): fakeSTTFactory, fakeTranscriber, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest, Transcript

### Community 16 - "adapter_test.go"
Cohesion: 0.29
Nodes (4): countingReference, playbackSource, recordingReference, RenderReference

### Community 17 - "Service"
Cohesion: 0.12
Nodes (4): captureAttempt, ensurePlaybackResult, Service, drainReplyStream()

### Community 18 - ".enableMic"
Cohesion: 0.18
Nodes (29): containsFloat(), TestConversationCreatedSwitchesTarget(), TestInitialVolumeAndLiveSetVolume(), TestRepeatedCyclesNoGoroutineLeak(), TestStopTearsDownActiveTurn(), TestTTSVoiceMapping(), TestPlaybackReferenceNilWithoutAEC(), startSpeakingTurn() (+21 more)

### Community 19 - "newTestEnv"
Cohesion: 0.11
Nodes (30): trackingReplyStream, TestCaptureBufferDropsFramesAndCountsLoss(), TestCaptureResampleAndDownmix(), TestVolumeWhileUnavailableAndStopIdempotent(), TestBargeInFalseDropsFramesDuringSpeaking(), TestBargeInToggleResetsVADAndSegmenter(), TestDefaultArbiterTimeout(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop() (+22 more)

### Community 20 - ".waitFor"
Cohesion: 0.24
Nodes (34): fakeMessage, transcriptScript, TestSwitchConversationWhileReplyActive(), TestDisableMicClearsPendingQueue(), TestDisableMicDuringBargeInStates(), newTranscriptScript(), playbackStreams(), sequenceDecisions() (+26 more)

### Community 21 - "EngineType"
Cohesion: 0.06
Nodes (30): fakeEngineCatalog, fakeEngineCatalog, profileLookup, registryFactory, Descriptor, EngineType, TestServiceSecrets(), validateSecretRef() (+22 more)

### Community 22 - "Profile"
Cohesion: 0.06
Nodes (40): TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), writeFileAtomic(), TestProfileStoreSaveEmptyCatalog(), TestValidateSTTProfile(), validSTTProfile(), ValidateSTTProfile() (+32 more)

### Community 23 - "ConversationID"
Cohesion: 0.10
Nodes (27): syncMessages(), assertConversationStored(), upsertConversation(), syncMessageStats(), memStore, Conversation, cloneDialogueConversation(), copyConversation() (+19 more)

### Community 24 - "logging_test.go"
Cohesion: 0.10
Nodes (39): lockedBuffer, ExcludeMessages(), decodeBufferRecords(), newJSONBufferLogger(), TestExcludeMessages(), TestExcludeMessagesDelegatesLevelControl(), TestExcludeMessagesKeepsOtherMessagesAtAllLevels(), TestExcludeMessagesNilAndEmpty() (+31 more)

### Community 25 - "context.CancelFunc"
Cohesion: 0.12
Nodes (9): enableState, micMonitorMode, micMonitorRun, micMonitorState, openedCapture, microphoneUnavailable(), micLevelSmooth(), TestMicLevelSmooth() (+1 more)

### Community 26 - "go_pkg_context"
Cohesion: 0.17
Nodes (5): MicLevelSink, AudioDeviceLister, AudioInput, AudioOutput, VoiceActivityDetectorFactory

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (41): devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5, @tailwindcss/vite@^4.3.5 (+33 more)

### Community 28 - "go_pkg_github_com_stretchr_testify_require"
Cohesion: 0.09
Nodes (38): findAnswer(), buildRequestBody(), hasRejectionPhrase(), mapBadRequestError(), mapStatusError(), rejectsStreamOptions(), rejectsTools(), toMessageDTO() (+30 more)

### Community 29 - "Service"
Cohesion: 0.13
Nodes (11): ProfileInUseError, ProfileUsage, newUsageAdapter(), newUsageAdapterFixture(), TestUsageAdapterMappingErrorsAndRepoFailure(), TestUsageAdapterRecordUsageMapsPricingAndTool(), TestUsageAdapterSpeechAndDecision(), TestSettingsSelectArbiterProfileWithEngineCatalog() (+3 more)

### Community 30 - "config/config_test.go"
Cohesion: 0.08
Nodes (40): Config, scalarConfig, staticProvider, newSecretStore(), writeFileAtomic(), ConfigFilePath(), DefaultConfigDir(), EnvFilePath() (+32 more)

### Community 31 - "VoiceSessionID"
Cohesion: 0.07
Nodes (28): testClock, BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed (+20 more)

### Community 32 - "ChatChunk"
Cohesion: 0.07
Nodes (15): mapFinishReason(), parseChunk(), blockingStream, cancelThenEOFStream, ignoreCancelStream, memStream, releaseStream, roundResult (+7 more)

### Community 33 - "New"
Cohesion: 0.11
Nodes (56): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), NewSynthesizer(), normalizeLanguage(), normalizeParams(), parseParams() (+48 more)

### Community 34 - ".Get"
Cohesion: 0.23
Nodes (9): mapReadError(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef(), validateValue() (+1 more)

### Community 36 - "speexdsp_cgo_test.go"
Cohesion: 0.06
Nodes (74): absInt(), defaultAlignConfig(), estimateLag(), frameRMS(), newAligner(), newEstimateScratch(), newSampleHistory(), samplesToDuration() (+66 more)

### Community 38 - ".disableMic"
Cohesion: 0.19
Nodes (20): fakeEchoCanceller, fakeEchoFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious() (+12 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (15): fakeAudioOutput, fakePlaybackStream, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream(), isDeviceError() (+7 more)

### Community 40 - "sync.Mutex"
Cohesion: 0.14
Nodes (10): VoiceMicLevelEvent, VoiceReplyDoneEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, fakeEmitter, panicOnceEmitter (+2 more)

### Community 41 - "NewSegmenter"
Cohesion: 0.15
Nodes (20): ProcessResult, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), finite(), NewSegmenter() (+12 more)

### Community 42 - "journalFormat.ts"
Cohesion: 0.04
Nodes (87): isRecordingLevel(), isShowFilter(), JournalControlsProps, copyTextToClipboard(), JournalDetail(), JournalFooter(), JournalFooterProps, Separator() (+79 more)

### Community 43 - "newFixture"
Cohesion: 0.15
Nodes (30): New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors() (+22 more)

### Community 44 - "New"
Cohesion: 0.13
Nodes (31): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewTranscriber(), normalizeLanguage(), resolveLanguage() (+23 more)

### Community 45 - "go_pkg_context"
Cohesion: 0.36
Nodes (8): contextAwareStream, createConversationResult, ContextWindowReporter, conversationRow, messageUpsert, statsStepJSON, statsUsageJSON, summaryRow

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (39): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+31 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.19
Nodes (18): decodePlaybackF32(), TestPlaybackSourceFillNoAllocs(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext() (+10 more)

### Community 49 - "Button"
Cohesion: 0.07
Nodes (45): App(), AppSidebar(), NAV_ITEMS, ThemeToggle(), Button(), buttonVariants, ChatScreen(), StatsPanel (+37 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.18
Nodes (5): fakeCaptureStream, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo

### Community 51 - "captureLogHandler"
Cohesion: 0.11
Nodes (7): capturedLogRecord, captureLogHandler, CanonicalLevel(), canonicalSlogLevel(), slogLevel(), fanoutHandler, filterHandler

### Community 52 - "DialogueStream"
Cohesion: 0.12
Nodes (14): hookDialogue, dialogueAdapter, dialogueChatFactory, dialogueChatModel, dialogueMemStore, e2eDialogue, mapDialogueError(), newDialogueMemStore() (+6 more)

### Community 53 - "New"
Cohesion: 0.11
Nodes (33): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest() (+25 more)

### Community 54 - "time.Duration"
Cohesion: 0.16
Nodes (15): config, config, config, Segment, serviceOptions, config, BuildDeps, ReferenceRingCapacity() (+7 more)

### Community 55 - "DefaultGenerationParams"
Cohesion: 0.19
Nodes (25): requestBudget, messagesTokens(), messageTokens(), outputReserve(), planRequestBudget(), splitHistoryUnits(), budgetAssistant(), budgetLogger() (+17 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.12
Nodes (11): newClipStream(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, newFakeTTSFactory(), clipStream, AudioClip (+3 more)

### Community 57 - "JournalStream"
Cohesion: 0.27
Nodes (3): initialJournalStreamState(), JournalStream, useJournalStream()

### Community 58 - "fakeDecisionModel"
Cohesion: 0.15
Nodes (14): containsOption(), derefInt(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), validateRequest(), fakeDecisionModel, DecisionModel (+6 more)

### Community 59 - "JournalApp.tsx"
Cohesion: 0.06
Nodes (47): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, recharts@^3.11.3 (+39 more)

### Community 60 - "newTestDB"
Cohesion: 0.11
Nodes (61): NewConversationRepository(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage(), streamingFixture() (+53 more)

### Community 61 - "ChatRequest"
Cohesion: 0.11
Nodes (10): budgetTestModel, fakeChatModel, memModel, plainBudgetModel, reportingModel, requestLog, windowedChatModel, windowDecisionModel (+2 more)

### Community 62 - "VoiceBackend"
Cohesion: 0.14
Nodes (11): NewVoiceService(), boolText(), floatText(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic(), TestVoiceServiceGetAudioDevices(), TestVoiceServiceGetVoiceStatus(), TestVoiceServiceMicMonitor() (+3 more)

### Community 63 - "detector_test.go"
Cohesion: 0.14
Nodes (21): NewFactory(), cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames() (+13 more)

### Community 64 - "Dependencies"
Cohesion: 0.17
Nodes (13): blockingUsageRecorder, Dependencies, recordingVoiceUsage, voiceDependencies, decisionOutcome(), UsageRecorder, DecisionUsageEntry, EchoCancellerFactory (+5 more)

### Community 65 - "model_test.go"
Cohesion: 0.22
Nodes (29): ValidateDecisionProfile(), NewDecisionModel(), buildModel(), testConfig(), TestDecisionModelBadRequestSnippet(), TestDecisionModelBodyTooLarge(), TestDecisionModelCloseIdempotent(), TestDecisionModelContextAlreadyCanceled() (+21 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.10
Nodes (14): newSSEStream(), newPCMStream(), blockingChatStream, blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody(), TestIdleTimeoutReaderActiveReadsResetTimer() (+6 more)

### Community 68 - "AudioChunk"
Cohesion: 0.25
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 69 - "VoiceActivityDetector"
Cohesion: 0.15
Nodes (3): fakeVAD, e2eVAD, VoiceActivityDetector

### Community 70 - "net/http.Response"
Cohesion: 0.12
Nodes (16): headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit(), ErrorSnippet() (+8 more)

### Community 72 - "Service"
Cohesion: 0.06
Nodes (38): convIDFromString(), conversationLock, eventRecordingStore, generation, recordedUsageCall, recordingUsageRecorder, SendMessageCommand, SendUserMessagesCommand (+30 more)

### Community 73 - "GenerationParams"
Cohesion: 0.22
Nodes (12): GenerationParams, TestGenerationParamsValidate(), withFrequency(), withMaxTokens(), withPresence(), withSeed(), withStop(), withTemperature() (+4 more)

### Community 74 - "ReferenceRing"
Cohesion: 0.14
Nodes (18): captureEchoStage, playbackReference, ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes() (+10 more)

### Community 75 - "usageAdapter"
Cohesion: 0.20
Nodes (9): fromUsageRecordRow(), usageAdapter, Kind, Outcome, UsageKind, clonePricing(), usageKindFromConversation(), usageOutcomeFromConversation() (+1 more)

### Community 76 - "setupWithOptions"
Cohesion: 0.22
Nodes (23): newFakeStore(), seedConversation(), TestRecoverInterruptedGenerations(), TestRecoverInterruptedGenerationsErrors(), Option, NewService(), setupWithOptions(), TestSendMessageDirective() (+15 more)

### Community 77 - "isRecord"
Cohesion: 0.35
Nodes (17): emptyOverallUsage(), isRecord(), normalizeContext(), normalizeCostBreakdown(), normalizeCostSummary(), normalizeDialogueUsage(), normalizeMessageStats(), normalizeModelRefs() (+9 more)

### Community 78 - "EventSink"
Cohesion: 0.17
Nodes (10): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueueNilSpoolFallback() (+2 more)

### Community 79 - "EventSink"
Cohesion: 0.15
Nodes (11): NewEventSpool(), newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), prepareVoiceEventSpool(), TestPrepareVoiceEventSpoolClearsLeftovers() (+3 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 81 - "ArbiterConfig"
Cohesion: 0.26
Nodes (6): fakeArbiter, normalizeArbiterResult(), ArbiterConfig, ArbiterInput, ArbiterResult, InterruptionArbiter

### Community 82 - "NewJournalService"
Cohesion: 0.11
Nodes (14): NewJournalService(), normalizeJournalSource(), normalizeSinceBytes(), normalizeTailBytes(), normalizeTailLines(), TestJournalServiceGetJournalInfo(), TestJournalServiceOpenJournalLocation(), TestJournalServiceReadJournalSince() (+6 more)

### Community 83 - "frameQueue"
Cohesion: 0.22
Nodes (7): captureDataProc(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestFrameQueueDropsOnOverflow(), newFrameQueue(), captureSource, frameQueue

### Community 84 - "eventBuffer"
Cohesion: 0.26
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "fakeSettingsBackend"
Cohesion: 0.06
Nodes (16): DefaultModelPatch, GenerationParamsPatch, TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError() (+8 more)

### Community 86 - ".Open"
Cohesion: 0.12
Nodes (13): fakeJournalWindow, fakeJournalWindows, journalScreenProvider, journalWindowHandle, journalWindowOpener, journalWindowOrchestrator, wailsJournalWindow, newJournalWindowOrchestrator() (+5 more)

### Community 87 - "sentence.go"
Cohesion: 0.21
Nodes (15): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), firstBoundary(), isClosingRune(), isTerminator(), NewSentenceSplitter() (+7 more)

### Community 88 - "logfile_test.go"
Cohesion: 0.12
Nodes (36): findNextNewline(), isTransientOpenError(), lastLineBoundary(), NewReader(), normalizeSinceBytes(), normalizeTailLimits(), readTailLines(), splitLines() (+28 more)

### Community 89 - "statsFormat.ts"
Cohesion: 0.07
Nodes (95): ChartConfig, ChartContainer(), ContextIndicator(), MessageStats(), Row(), Section(), toolValue(), ActivityCard() (+87 more)

### Community 90 - "conversation/app/service_test.go"
Cohesion: 0.11
Nodes (62): newRequestsRecorder(), scriptedToolCallChunk(), compactProfile(), populateOldUnit(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsOldUnits() (+54 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "newVoiceBackend"
Cohesion: 0.20
Nodes (13): TestEnvironmentCloseIsIdempotent(), TestEnvironmentInitializeIsIdempotent(), TestMain(), CloseEnvironment(), Initialize(), voiceCloser, newVoiceBackend(), TestNewVoiceBackendFallsBackWithoutONNXRuntime() (+5 more)

### Community 93 - "testEnv"
Cohesion: 0.11
Nodes (17): controlledReplyStream, testEnv, turnFailureKind, ToPlayback(), newControlledReplyStream(), runDeferredFailureCase(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(), TestCaptureDeviceSelection() (+9 more)

### Community 94 - "journalAdapter"
Cohesion: 0.15
Nodes (13): journalAdapter, journalOpener, newJournalAdapter(), TestJournalAdapterGetJournalInfoWithoutReader(), TestJournalAdapterOpenJournalLocation(), TestJournalAdapterReadErrors(), fakeJournalBackend, JournalBatch (+5 more)

### Community 95 - "voice_session_test.go"
Cohesion: 0.26
Nodes (19): bargeInCapturingSession(), bargeInTranscribingSession(), capturingSession(), eventNames(), listeningSession(), newSession(), speakingSession(), TestInterruptionDecisionValidate() (+11 more)

### Community 96 - "testSignal"
Cohesion: 0.29
Nodes (10): Frame, Framer, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush(), TestFramerReset(), TestFramerWrite(), testSignal() (+2 more)

### Community 98 - "ReplyEvent"
Cohesion: 0.16
Nodes (8): ReplyEvent, ReplyEventKind, dialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind(), DialogueEventKind, scriptedReplyStream, signalingReplyStream

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.42
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - "newTestService"
Cohesion: 0.09
Nodes (42): fakeSecretStore, testService, discardLogger(), newTestSettingsService(), TestRegistryFactoryResolvesProfile(), Option, New(), baseProfiles() (+34 more)

### Community 102 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.15
Nodes (8): fakeAudioInput, e2eAudioInput, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter(), CaptureRequest

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.23
Nodes (14): itoa(), newCountingDialogueStream(), TestPhraseQueueBackpressure(), Option, NewService(), TestNewServiceValidation(), WithArbiterTimeout(), WithCaptureBufferCapacity() (+6 more)

### Community 104 - "sequenceSink"
Cohesion: 0.17
Nodes (3): countingSink, sequenceSink, VoiceConversationCreatedEvent

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "capturePipeline"
Cohesion: 0.12
Nodes (24): captureFramer, capturePipeline, Resampler, estimateFrequency(), sine(), toneAmplitude(), NewResampler(), Resample() (+16 more)

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 108 - "journalStream.ts"
Cohesion: 0.12
Nodes (17): formatClockTime(), ParsedJournalLine, JournalLineItem, JOURNAL_BACKFILL_CHUNK_BYTES, JOURNAL_LIVE_CHUNK_BYTES, JOURNAL_PARSE_SLICE_LINES, JOURNAL_PAUSE_MAX_BYTES, JOURNAL_POLL_INTERVAL_MS (+9 more)

### Community 109 - "e2eSink"
Cohesion: 0.24
Nodes (4): VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 110 - "VoiceSession"
Cohesion: 0.28
Nodes (3): VoiceSession, VoiceState, transcriptTarget()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "NewConversationID"
Cohesion: 0.09
Nodes (31): CostBreakdown, MessageCost, NewConversationID(), NewMessageID(), ParseConversationID(), TestNewIDs(), errorText(), NewChatService() (+23 more)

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

### Community 118 - "normalizeJournalTail"
Cohesion: 0.21
Nodes (9): booleanOr(), nonNegativeNumberOr(), normalizeJournalBatch(), normalizeJournalInfo(), normalizeJournalSource(), normalizeJournalTail(), normalizeRecordingLevel(), normalizeRecordingLevelResult() (+1 more)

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

### Community 125 - "DecodeWAV"
Cohesion: 0.18
Nodes (12): Clip, validSampleRate(), clampSample(), decodeFloat32(), decodePCM16(), DecodeWAV(), EncodeWAVPCM16(), parseWAVFmt() (+4 more)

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

### Community 133 - "ModelProfile"
Cohesion: 0.24
Nodes (7): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, testProfile(), ProfileProvider

### Community 134 - "wailsJournalHost"
Cohesion: 0.26
Nodes (4): appEmitter, fakeJournalScreens, journalWorkArea, wailsJournalHost

### Community 135 - "go_pkg_fmt"
Cohesion: 0.06
Nodes (25): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+17 more)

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
Cohesion: 0.16
Nodes (3): gatedSink, newGatedSink(), TestRunEventsFinalDrainIncludesSpill()

### Community 144 - "audio-purity"
Cohesion: 0.67
Nodes (3): deny, files, audio-purity

### Community 145 - "settings-app-boundaries"
Cohesion: 0.67
Nodes (3): settings-app-boundaries, deny, files

### Community 146 - "context.Context"
Cohesion: 0.04
Nodes (40): New(), newBackend(), TestNonWindowsBackendUnavailable(), newBackend(), TestWindowsKeyringSmoke(), TestWindowsBackendValidatesBeforeWinAPI(), staticSecrets, staticSecrets (+32 more)

### Community 147 - "usage/app/service.go"
Cohesion: 0.23
Nodes (11): Option, Service, NewService(), floatPtr(), TestServiceRecord(), TestServiceRecordValidationAndRepoError(), TestServiceSummaries(), WithClock() (+3 more)

### Community 148 - "monitor_test.go"
Cohesion: 0.17
Nodes (22): TestBargeInPreferredErrorKeepsLastValue(), TestNewServiceRejectsNonPositiveMicLevelInterval(), monitorSamples(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelFromSamples(), TestMicLevelIntervalDefault(), TestMicLevelsBypassEventBufferAndSpool() (+14 more)

### Community 149 - "testTranscript"
Cohesion: 0.47
Nodes (5): sttResult, Transcript, NewTranscript(), TestNewTranscript(), testTranscript()

### Community 150 - "newTestCaptureStream"
Cohesion: 0.23
Nodes (11): captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames(), TestCaptureStreamFramePoolIsBoundedAndRecycles(), TestCaptureStreamQueueCapacityIsEight(), TestCaptureStreamReadAfterCloseIgnoresBufferedFrames() (+3 more)

### Community 152 - "estimateTokens"
Cohesion: 0.67
Nodes (4): estimateTokens(), estimateToolsTokens(), messageBudgetTokens(), TestEstimateTokens()

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 154 - "JournalBounds"
Cohesion: 0.24
Nodes (5): fakeJournalOpener, clampJournalBounds(), TestClampJournalBounds(), TestJournalServiceOpenJournal(), JournalBounds

### Community 155 - ".executeTool"
Cohesion: 0.26
Nodes (8): createConversationTool, fakeTool, toolExec, ToolResult, encodeToolError(), errorToolResult(), isJSONObject(), ToolCall

### Community 156 - "AppTool"
Cohesion: 0.23
Nodes (6): AppTool, memTool, overlayRegistry, ToolRegistry, toolRegistry, ToolDefinition

### Community 157 - "blockingSink"
Cohesion: 0.20
Nodes (3): blockingSink, panicOnceSink, VoiceReplyCancelledEvent

### Community 158 - "Record"
Cohesion: 0.33
Nodes (5): fakeRepo, recordingUsageRepo, Record, estimateCost(), roundedMicros()

### Community 160 - "domain/usage_test.go"
Cohesion: 0.28
Nodes (13): NewRecord(), baseRecord(), floatPtr(), int64Ptr(), TestMessageCosts(), TestMessageCostsRoundingKeepsComponentsSummingToTotal(), TestNewRecordCostMath(), TestNewRecordNormalizesTotalAndSnapshotsPricing() (+5 more)

### Community 162 - "NewPlaybackConverter"
Cohesion: 0.38
Nodes (8): PlaybackConverter, NewPlaybackConverter(), TestPlaybackConverterAppendsToDst(), TestPlaybackConverterEmptyChunk(), TestPlaybackConverterReusedDstNoAllocs(), TestPlaybackConverterStereoUpmix(), TestPlaybackConverterStreamingMatchesToPlayback(), TestPlaybackConverterValidation()

### Community 163 - ".AttachMainWindow"
Cohesion: 0.29
Nodes (3): fakeMainWindow, journalMainWindow, wailsMainWindow

### Community 164 - "sync.Mutex"
Cohesion: 0.08
Nodes (14): controlledDialogueReply, countingDialogueStream, dialogueRequest, fakeConversation, fakeDialogue, fakeReplyStream, replyOrErr, replyRun (+6 more)

### Community 165 - ".SpeechEnded"
Cohesion: 0.53
Nodes (5): SpeechSegment, NewSpeechSegment(), TestNewSpeechSegment(), TestVoiceSessionEventPayloads(), TestVoiceSessionSpeechEndedRejectsInvalidSegment()

### Community 166 - "chart.tsx"
Cohesion: 0.25
Nodes (10): ChartContext, ChartContextProps, ChartLegendContent(), ChartStyle(), ChartTooltipContent(), getPayloadConfigFromPayload(), INITIAL_DIMENSION, THEMES (+2 more)

### Community 167 - "toolCallAccumulator"
Cohesion: 0.33
Nodes (3): pendingToolCall, toolCallAccumulator, ToolCallDelta

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

### Community 173 - ".TranscriptReady"
Cohesion: 0.23
Nodes (11): InterruptionDecision, decisionTarget(), arbitratingSession(), TestNewVoiceSession(), TestVoiceSessionBargeInWithArbiter(), TestVoiceSessionBargeInWithoutArbiter(), TestVoiceSessionInterruptedRequiresMic(), TestVoiceSessionInterruptingClearedAfterDecision() (+3 more)

### Community 174 - "loadVoiceService"
Cohesion: 0.29
Nodes (4): loadVoiceService(), normalizeAudioDevice(), voiceBindingsAvailable(), voiceCall()

### Community 176 - "requireSamples"
Cohesion: 0.24
Nodes (11): Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip(), Upmix(), upmix() (+3 more)

### Community 178 - "DecisionModel"
Cohesion: 0.38
Nodes (3): contextWindow(), withContextError(), DecisionModel

### Community 182 - "toUsageInsertRow"
Cohesion: 0.50
Nodes (3): toUsageInsertRow(), usageInsertRow, usageRecordRow

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 589 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **20 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `turnState`, `ProfileID`, `aec_e2e_test.go`, `Run`, `unavailableVoiceBackend`, `context.CancelFunc`, `go_pkg_context`, `VoiceSessionID`, `fakePlaybackStream`, `sync.Mutex`, `time.Duration`, `Dependencies`, `sync.Once`, `ReferenceRing`, `ArbiterConfig`, `frameQueue`, `eventBuffer`, `TestPhraseQueueBackpressure`, `capturePipeline`, `VoiceSession`, `gatedSink`, `context.Context`, `testTranscript`, `AudioDevices`?**
  _High betweenness centrality (0.025) - this node is a cross-community bridge._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.04101161995898838 - nodes in this community are weakly interconnected._
- **Why does `ProfileID` connect `ProfileID` to `voice/ports/ports.go`, `ReplyStats`, `Settings`, `testing.T`, `Run`, `fakeSTTFactory`, `.enableMic`, `newTestEnv`, `.waitFor`, `EngineType`, `Profile`, `Service`, `fakePlaybackStream`, `DefaultGenerationParams`, `SynthesizeRequest`, `Dependencies`, `usageAdapter`, `ArbiterConfig`, `fakeSettingsBackend`, `conversation/app/service_test.go`, `newTestService`, `ModelProfile`, `context.Context`, `testTranscript`, `.Get`, `DecisionModel`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `voice/ports/ports.go` be split into smaller, more focused modules?**
  _Cohesion score 0.10207570207570207 - nodes in this community are weakly interconnected._
- **Why does `eventBuffer` connect `eventBuffer` to `Service`, `context.CancelFunc`, `go_pkg_context`, `sync.Mutex`, `time.Duration`, `EventSink`, `EventSink`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `ReplyStats` be split into smaller, more focused modules?**
  _Cohesion score 0.06778846153846153 - nodes in this community are weakly interconnected._