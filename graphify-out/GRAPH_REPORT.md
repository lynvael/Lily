# Graph Report - Lily  (2026-12-26)

## Corpus Check
- 346 files · ~413,731 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 5224 nodes · 20744 edges · 190 communities (170 shown, 20 thin omitted)
- Extraction: 79% EXTRACTED · 21% INFERRED · 0% AMBIGUOUS · INFERRED: 4265 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `97ccd87a`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice/ports/ports.go
- settings/app/service_test.go
- ReplyStats
- ProfileID
- Profile
- mockBackend.ts
- llm/openai/openai_test.go
- createWailsBackend
- Settings
- wailsBackend.ts
- testing.T
- MessageID
- VoiceBackend
- mockBackend.ts
- fakeSTTFactory
- setupWithOptions
- Service
- recordingSink
- collect
- .waitFor
- EngineType
- Conversation
- fakeStore
- NewWithFile
- conversation/app/service_test.go
- voice/app/fakes_test.go
- package.json
- go_pkg_github_com_stretchr_testify_require
- captureLogHandler
- config/config_test.go
- VoiceSessionID
- ModelProfile
- New
- db_test.go
- Backend
- speexdsp/config.go
- context.Context
- .disableMic
- fakePlaybackStream
- sync.Mutex
- NewSegmenter
- journalFormat.ts
- VoiceBackend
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
- sileroonnx/model.go
- JournalApp.tsx
- newTestDB
- setupWindowed
- requireORT
- testEnv
- VoiceActivityDetector
- buildModel
- .OpenCapture
- sync.Once
- align_test.go
- align.go
- DialogueStream
- sequenceSink
- .Open
- NoiseSuppression
- ReferenceRing
- controlledReplyStream
- ProfileForm.tsx
- go_pkg_context
- EventSink
- EventSink
- compilerOptions
- isRecord
- NewJournalService
- newTestCaptureStream
- eventBuffer
- SettingsService
- journalWindowHandle
- sentence.go
- logfile_test.go
- statsFormat.ts
- ChatChunk
- components.json
- speexdsp_cgo_test.go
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
- Resample
- .stateNamesAfter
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
- testSignal
- SettingsServiceModule
- rules
- exclusions
- includes
- Summarize
- linters
- New
- fetch:onnxruntime
- vite-env.d.ts
- conversation-boundaries
- conversation-domain-isolation
- domain-purity
- engines-purity
- platform-purity
- VoiceReplyCancelledEvent
- Outcome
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
- ExcludeMessages
- DialogueSummary
- JournalBounds
- AudioDevices
- sync.Mutex
- readJSONRecords
- Record
- fakeStore
- domain/usage_test.go
- VoiceReplyDeltaEvent
- normalizeJournalTail
- findRepoFile
- fakeDialogue
- loadVoiceService
- ReplyEvent
- NewService
- usage-boundaries
- voice-boundaries
- .TranscriptReady
- loadChatService
- VoiceConversationCreatedEvent
- settingsStore.ts
- rotatingWriter
- .ReadJournalSince
- MessageCost
- TestVoiceServiceGetVoiceStatus
- fakeJournalBackend
- VoiceServiceModule
- resolveLibraryPath
- fakeReplyStream
- mapDialogueEventKind
- .PushRender
- .InterruptionDecided
- Conversation
- ProfilesSnapshot

## God Nodes (most connected - your core abstractions)
1. `Service` - 128 edges
2. `newTestEnv()` - 126 edges
3. `ProfileID` - 123 edges
4. `MockBackend` - 86 edges
5. `ConversationID` - 74 edges
6. `Conversation` - 70 edges
7. `createConversation()` - 62 edges
8. `Settings` - 61 edges
9. `SettingsScreen()` - 58 edges
10. `Profile` - 58 edges

## Surprising Connections (you probably didn't know these)
- `Run()` --calls--> `New()`  [EXTRACTED]
  internal/bootstrap/app.go → adapters/settings/file/store.go
- `paramsFromDomain()` --references--> `GenerationParams`  [EXTRACTED]
  adapters/settings/file/store.go → internal/conversation/domain/params.go
- `sampleSettings()` --calls--> `ProfileID`  [EXTRACTED]
  adapters/settings/file/store_test.go → internal/engines/engines.go
- `TestStoreLoadMissingFile()` --calls--> `DefaultGenerationParams()`  [EXTRACTED]
  adapters/settings/file/store_test.go → internal/conversation/domain/params.go
- `TestStoreSaveLoadRoundTrip()` --calls--> `ProfileID`  [EXTRACTED]
  adapters/settings/file/store_test.go → internal/engines/engines.go

## Import Cycles
- 2-file cycle: `adapters/settings/file/profiles_test.go -> adapters/settings/file/store_test.go -> adapters/settings/file/profiles_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/settings/domain/profile_test.go -> internal/settings/domain/settings_test.go -> internal/settings/domain/profile_test.go`
- 2-file cycle: `internal/audio/playback_converter_test.go -> internal/audio/reference_contract_test.go -> internal/audio/playback_converter_test.go`
- 2-file cycle: `internal/voice/domain/speech_test.go -> internal/voice/domain/voice_session_test.go -> internal/voice/domain/speech_test.go`
- 2-file cycle: `adapters/arbiter/decision/arbiter_test.go -> adapters/arbiter/decision/context_window_test.go -> adapters/arbiter/decision/arbiter_test.go`
- 2-file cycle: `internal/ui/journal_service_test.go -> internal/ui/services_test.go -> internal/ui/journal_service_test.go`
- 2-file cycle: `internal/ui/journal_service_test.go -> internal/ui/profiles_service_test.go -> internal/ui/journal_service_test.go`
- 2-file cycle: `internal/ui/journal_service_test.go -> internal/ui/voice_service_test.go -> internal/ui/journal_service_test.go`
- 2-file cycle: `internal/ui/profiles_service_test.go -> internal/ui/services_test.go -> internal/ui/profiles_service_test.go`
- 2-file cycle: `internal/ui/profiles_service_test.go -> internal/ui/stats_service_test.go -> internal/ui/profiles_service_test.go`
- 2-file cycle: `internal/ui/profiles_service_test.go -> internal/ui/voice_service_test.go -> internal/ui/profiles_service_test.go`
- 2-file cycle: `internal/ui/services_test.go -> internal/ui/stats_service_test.go -> internal/ui/services_test.go`
- 2-file cycle: `internal/ui/services_test.go -> internal/ui/voice_service_test.go -> internal/ui/services_test.go`
- 2-file cycle: `internal/ui/stats_service_test.go -> internal/ui/voice_service_test.go -> internal/ui/stats_service_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/fakes_test.go`

## Communities (190 total, 20 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.05
Nodes (72): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+64 more)

### Community 1 - "voice/ports/ports.go"
Cohesion: 0.10
Nodes (33): floatPtr(), paramSpecs(), paramsFromDomain(), paramSpecs(), floatSpecPtr(), paramSpecs(), TestValidateProfile(), validOmnivoiceProfile() (+25 more)

### Community 2 - "settings/app/service_test.go"
Cohesion: 0.08
Nodes (49): fakeSecretStore, testService, newUsageAdapterFixture(), pricedCatalog(), TestUsageAdapterMappingErrorsAndRepoFailure(), TestUsageAdapterSpeechAndDecision(), discardLogger(), newTestSettingsService() (+41 more)

### Community 3 - "ReplyStats"
Cohesion: 0.09
Nodes (30): getConversation(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps(), loadMessageStats(), restoreMessageStats(), statsStepDuration() (+22 more)

### Community 4 - "ProfileID"
Cohesion: 0.13
Nodes (18): fakeChatFactory, fakeProfiles, memFactory, ProfileInUseError, ProfileUsage, e2eTTSFactory, engineCatalog, fakeDecisionFactory (+10 more)

### Community 5 - "Profile"
Cohesion: 0.04
Nodes (62): DecisionDescriptor(), floatPtr(), TestDecisionDescriptor(), LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), TestValidateLLMProfile(), validLLMProfile() (+54 more)

### Community 6 - "mockBackend.ts"
Cohesion: 0.05
Nodes (40): JournalSinceRequest, JournalTailRequest, TokenStats, DEFAULT_MAX_TOKENS, DEFAULT_NOISE_SUPPRESSION, DEFAULT_NOISE_SUPPRESSION_DB, DEFAULT_TTS_PHRASE_LIMIT_RUNES, MAX_ARBITER_PROMPT_LENGTH (+32 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.06
Nodes (62): buildRequestBody(), Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler() (+54 more)

### Community 8 - "createWailsBackend"
Cohesion: 0.08
Nodes (7): createWailsBackend(), loadSettingsService(), normalizeProfile(), normalizeProfilesSnapshot(), normalizeSecretStatus(), normalizeSettings(), settingsCall()

### Community 9 - "Settings"
Cohesion: 0.07
Nodes (47): New(), sampleSettings(), testStore(), TestStoreLoadExplicitNoiseSuppressionFalseZeroKept(), TestStoreLoadExplicitTTSPhraseLimitKept(), TestStoreLoadInvalidJSON(), TestStoreLoadInvalidSettings(), TestStoreLoadInvalidVoiceFields() (+39 more)

### Community 10 - "wailsBackend.ts"
Cohesion: 0.08
Nodes (30): InterruptionDecision, chatServiceModules, ConversationCreatedPayload, firstLoader(), journalBindingsAvailable(), journalCall(), journalServiceModules, loadJournalService() (+22 more)

### Community 11 - "testing.T"
Cohesion: 0.05
Nodes (63): TestDefaultPrompts(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles(), TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(), TestProfileStoreSaveEmptyCatalog() (+55 more)

### Community 12 - "MessageID"
Cohesion: 0.13
Nodes (17): parseRole(), parseStatus(), restoreMessage(), Message, MessageID, MessageStatus, Role, TestUsageAdapterRecordUsageMapsPricingAndTool() (+9 more)

### Community 13 - "VoiceBackend"
Cohesion: 0.13
Nodes (6): VoiceStatus, unavailableVoiceBackend, clampVolume(), newUnavailableVoiceBackend(), TestUnavailableVoiceBackend(), fakeVoiceBackend

### Community 14 - "mockBackend.ts"
Cohesion: 0.05
Nodes (19): Conversation, ConversationSummary, JournalBatch, JournalTail, RecordingLevel, Settings, contextFromMessages(), delay() (+11 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.13
Nodes (10): TestFactoryRegistryBuild(), fakeSTTFactory, fakeTranscriber, transcriptScript, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment (+2 more)

### Community 16 - "setupWithOptions"
Cohesion: 0.40
Nodes (14): Option, setupWithOptions(), WithClock(), WithUsageRecorder(), newTestClock(), terminalEvent(), TestSendMessageBudgetFailureHasNoStatsOrEntries(), TestSendMessageCancelledMidStreamRecordsStats() (+6 more)

### Community 17 - "Service"
Cohesion: 0.14
Nodes (7): micMonitorMode, micMonitorRun, micMonitorState, openedCapture, micLevelSmooth(), TestMicLevelSmooth(), CaptureStream

### Community 19 - "collect"
Cohesion: 0.30
Nodes (19): newRequestsRecorder(), scriptedToolCallChunk(), kinds(), TestSendMessageToolDefinitions(), TestSendMessageToolLoopAccumulatesMultipleCalls(), TestSendMessageToolLoopCancelBetweenRounds(), TestSendMessageToolLoopCancelDuringToolExecute(), TestSendMessageToolLoopEmptyFinalText() (+11 more)

### Community 20 - ".waitFor"
Cohesion: 0.22
Nodes (48): fakeMessage, containsFloat(), TestConversationCreatedSwitchesTarget(), TestInitialVolumeAndLiveSetVolume(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn() (+40 more)

### Community 21 - "EngineType"
Cohesion: 0.09
Nodes (24): TestServiceSecrets(), validateSecretRef(), decodeProfileParams(), degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend() (+16 more)

### Community 22 - "Conversation"
Cohesion: 0.14
Nodes (22): syncMessages(), assertConversationStored(), upsertConversation(), syncMessageStats(), memStore, Conversation, cloneDialogueConversation(), copyConversation() (+14 more)

### Community 23 - "fakeStore"
Cohesion: 0.12
Nodes (9): eventRecordingStore, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyFailed, AssistantReplyStarted, ConversationCreated, UserMessageAdded, resetFailedEvents() (+1 more)

### Community 24 - "NewWithFile"
Cohesion: 0.27
Nodes (13): NewWithFile(), readLogFile(), TestNewWithFileAppendsAcrossReopen(), TestNewWithFileCloseIsIdempotent(), TestNewWithFileConcurrentWrites(), TestNewWithFileRotatesAtOpen(), TestNewWithFileRotatesMidRun(), TestNewWithFileRotationErrorDoesNotPanic() (+5 more)

### Community 25 - "conversation/app/service_test.go"
Cohesion: 0.22
Nodes (24): createConversation(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation(), TestListConversations() (+16 more)

### Community 26 - "voice/app/fakes_test.go"
Cohesion: 0.15
Nodes (27): Params, parseParams(), Params, parseParams(), Clip, wavChunk, wavSpec, clampSample() (+19 more)

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (41): devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5, @tailwindcss/vite@^4.3.5 (+33 more)

### Community 28 - "go_pkg_github_com_stretchr_testify_require"
Cohesion: 0.08
Nodes (46): derefInt(), findAnswer(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), hasRejectionPhrase(), mapBadRequestError(), mapStatusError() (+38 more)

### Community 29 - "captureLogHandler"
Cohesion: 0.15
Nodes (4): capturedLogRecord, captureLogHandler, fanoutHandler, filterHandler

### Community 30 - "config/config_test.go"
Cohesion: 0.08
Nodes (37): Config, scalarConfig, staticProvider, writeFileAtomic(), ConfigFilePath(), DefaultConfigDir(), EnvFilePath(), envLogLevel() (+29 more)

### Community 31 - "VoiceSessionID"
Cohesion: 0.05
Nodes (25): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+17 more)

### Community 32 - "ModelProfile"
Cohesion: 0.20
Nodes (7): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, testProfile(), ProfileProvider

### Community 33 - "New"
Cohesion: 0.09
Nodes (54): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), normalizeLanguage(), normalizeParams(), parseParams(), resolveFormat() (+46 more)

### Community 34 - "db_test.go"
Cohesion: 0.14
Nodes (29): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+21 more)

### Community 36 - "speexdsp/config.go"
Cohesion: 0.19
Nodes (20): defaultConfig(), NewFactory(), TestFactoryConfigValidation(), TestFactoryDefaults(), TestNewRequestValidation(), WithDenoise(), WithEchoSuppress(), WithFilterMs() (+12 more)

### Community 37 - "context.Context"
Cohesion: 0.04
Nodes (17): DefaultModelPatch, GenerationParamsPatch, e2ePrefs, settingsAudioProfiles, shutdownWatcher, TestWatchContext(), watchContext(), noopVoiceCloser() (+9 more)

### Community 38 - ".disableMic"
Cohesion: 0.15
Nodes (22): fakeEchoCanceller, fakeEchoFactory, fakeVADFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe() (+14 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (15): fakeAudioOutput, fakePlaybackStream, playbackReference, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream(), isDeviceError() (+7 more)

### Community 40 - "sync.Mutex"
Cohesion: 0.27
Nodes (6): VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 41 - "NewSegmenter"
Cohesion: 0.15
Nodes (20): ProcessResult, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), finite(), NewSegmenter() (+12 more)

### Community 42 - "journalFormat.ts"
Cohesion: 0.04
Nodes (89): JournalControlsProps, copyTextToClipboard(), JournalDetail(), JournalDetailProps, JournalFooter(), JournalFooterProps, Separator(), detailHeaderMessage() (+81 more)

### Community 43 - "VoiceBackend"
Cohesion: 0.20
Nodes (8): NewVoiceService(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic(), TestVoiceServiceGetAudioDevices(), TestVoiceServiceMicMonitor(), TestVoiceServiceSetVolume(), VoiceBackend, VoiceService

### Community 44 - "New"
Cohesion: 0.16
Nodes (26): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), normalizeLanguage(), resolveLanguage(), TestCloseIdempotent() (+18 more)

### Community 45 - "go_pkg_context"
Cohesion: 0.34
Nodes (10): contextAwareStream, createConversationResult, TestEventBufferSize(), ContextWindowReporter, TestChatServiceTerminalEventNilStatsOmitted(), conversationRow, messageUpsert, statsStepJSON (+2 more)

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.07
Nodes (36): AudioDevice, AudioDevices, ContextOccupancy, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary, DialogueUsage (+28 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.19
Nodes (18): decodePlaybackF32(), TestPlaybackSourceFillNoAllocs(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext() (+10 more)

### Community 49 - "App.tsx"
Cohesion: 0.09
Nodes (23): App(), AppSidebar(), handleOpenJournal(), NAV_ITEMS, root, rootElement, ThemeToggle(), StatsPanelLayout (+15 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.11
Nodes (8): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest

### Community 51 - "backend.ts"
Cohesion: 0.06
Nodes (56): ADR-0006, Button(), buttonVariants, Textarea(), ChatScreen(), StatsPanel, StreamingIndicator(), Composer() (+48 more)

### Community 52 - "Service"
Cohesion: 0.09
Nodes (10): captureAttempt, enableState, ensurePlaybackResult, playbackRun, turnFailure, turnState, microphoneUnavailable(), Service (+2 more)

### Community 53 - "New"
Cohesion: 0.12
Nodes (31): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest() (+23 more)

### Community 54 - "time.Duration"
Cohesion: 0.12
Nodes (22): config, config, NewTranscriber(), WithLogger(), NewSynthesizer(), WithLogger(), config, Segment (+14 more)

### Community 55 - "planRequestBudget"
Cohesion: 0.05
Nodes (59): AppTool, createConversationTool, fakeTool, memTool, overlayRegistry, pendingToolCall, requestBudget, toolCallAccumulator (+51 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.12
Nodes (10): fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, RequestError(), TestRequestError(), newFakeTTSFactory(), AudioClip (+2 more)

### Community 57 - "ProfileCatalog"
Cohesion: 0.08
Nodes (29): NewProfileStore(), sampleCatalog(), TestProfileStoreRoundTrip(), TestProfileStoreSaveCreatesDirectory(), TestProfileStoreSaveFailureLeavesNoTempAndKeepsPath(), TestProfileStoreSaveOverwrites(), fakeProfileStore, fakeProfileStore (+21 more)

### Community 58 - "sileroonnx/model.go"
Cohesion: 0.28
Nodes (11): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+3 more)

### Community 59 - "JournalApp.tsx"
Cohesion: 0.08
Nodes (32): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, @wailsio/runtime@3.1.0 (+24 more)

### Community 60 - "newTestDB"
Cohesion: 0.26
Nodes (32): NewConversationRepository(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage(), streamingFixture() (+24 more)

### Community 61 - "setupWindowed"
Cohesion: 0.32
Nodes (12): compactProfile(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetDropsTools(), TestSendMessageContextBudgetFailsBeforeStream(), TestSendMessageContextBudgetSystemPromptTooLarge() (+4 more)

### Community 62 - "requireORT"
Cohesion: 0.15
Nodes (14): cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames(), TestDetectorCloseIsIdempotent() (+6 more)

### Community 63 - "testEnv"
Cohesion: 0.14
Nodes (10): testEnv, turnFailureKind, TestCaptureBufferDropsFramesAndCountsLoss(), TestBargeInFalseDropsFramesDuringSpeaking(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(), TestCaptureDeviceSelection(), contains(), defaultSamples() (+2 more)

### Community 64 - "VoiceActivityDetector"
Cohesion: 0.16
Nodes (11): NewFactory(), TestDetectorSessionsAreIndependent(), TestFactoryMissingAndMismatchedModel(), TestFactoryNewRequiresContext(), WithModelPath(), fakeVAD, EchoCanceller, EchoOptions (+3 more)

### Community 65 - "buildModel"
Cohesion: 0.07
Nodes (64): New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors() (+56 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.10
Nodes (15): newSSEStream(), decodePCM16Mono(), newPCMStream(), pcmBytesToSamples(), blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody() (+7 more)

### Community 68 - "align_test.go"
Cohesion: 0.35
Nodes (19): defaultAlignConfig(), newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband() (+11 more)

### Community 69 - "align.go"
Cohesion: 0.20
Nodes (12): absInt(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration(), scratchBuffer(), TestSampleHistoryCopyLast() (+4 more)

### Community 70 - "DialogueStream"
Cohesion: 0.17
Nodes (6): hookDialogue, e2eDialogue, formatConversationContext(), drainReplyStream(), DialogueMessage, DialogueStream

### Community 71 - "sequenceSink"
Cohesion: 0.15
Nodes (3): countingSink, sequenceSink, VoiceReplyDoneEvent

### Community 72 - ".Open"
Cohesion: 0.18
Nodes (12): fakeMainWindow, journalMainWindow, journalScreenProvider, journalWindowOpener, journalWindowOrchestrator, wailsMainWindow, newJournalWindowOrchestrator(), newFakeJournalWindows() (+4 more)

### Community 73 - "NoiseSuppression"
Cohesion: 0.10
Nodes (7): suppressionFor(), TestSuppressionMapping(), echoCancellerSnapshot, EchoStats, NoiseSuppression, Canceller, suppressionSettings

### Community 74 - "ReferenceRing"
Cohesion: 0.21
Nodes (15): ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate(), TestReferenceReaderUnderrunIsSilence() (+7 more)

### Community 75 - "controlledReplyStream"
Cohesion: 0.33
Nodes (6): controlledReplyStream, newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestReplyEventsEmptyAndFailed(), ArbiterDecision

### Community 76 - "ProfileForm.tsx"
Cohesion: 0.06
Nodes (51): MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions, onConfirmDelete(), renderProfile() (+43 more)

### Community 77 - "go_pkg_context"
Cohesion: 0.14
Nodes (21): Dependencies, MicLevelSink, splitterWrite, voiceEventEnvelope, voiceDependencies, decodeEventData(), isClosingRune(), isTerminator() (+13 more)

### Community 78 - "EventSink"
Cohesion: 0.14
Nodes (9): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction() (+1 more)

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
Cohesion: 0.12
Nodes (13): NewJournalService(), normalizeJournalSource(), normalizeTailBytes(), normalizeTailLines(), TestJournalServiceGetJournalInfo(), TestJournalServiceOpenJournalLocation(), TestJournalServiceReadJournalSince(), TestJournalServiceReadJournalSinceValidation() (+5 more)

### Community 83 - "newTestCaptureStream"
Cohesion: 0.13
Nodes (19): captureDataProc(), captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames() (+11 more)

### Community 84 - "eventBuffer"
Cohesion: 0.26
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "SettingsService"
Cohesion: 0.12
Nodes (12): TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError(), TestSettingsServiceUpdateVoiceSettings(), NewSettingsService() (+4 more)

### Community 86 - "journalWindowHandle"
Cohesion: 0.15
Nodes (4): fakeJournalWindow, fakeJournalWindows, journalWindowHandle, wailsJournalWindow

### Community 87 - "sentence.go"
Cohesion: 0.24
Nodes (11): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), NewSentenceSplitter(), TestDefaultSentenceSplitterBuffersShortReply(), TestDefaultSentenceSplitterLimit(), TestSentenceSplitter() (+3 more)

### Community 88 - "logfile_test.go"
Cohesion: 0.12
Nodes (36): findNextNewline(), isTransientOpenError(), lastLineBoundary(), NewReader(), normalizeSinceBytes(), normalizeTailLimits(), readTailLines(), splitLines() (+28 more)

### Community 89 - "statsFormat.ts"
Cohesion: 0.06
Nodes (108): recharts@^3.11.3, ChartConfig, ChartContainer(), ChartContext, ChartContextProps, ChartLegendContent(), ChartStyle(), ChartTooltipContent() (+100 more)

### Community 90 - "ChatChunk"
Cohesion: 0.07
Nodes (15): mapFinishReason(), parseChunk(), blockingStream, cancelThenEOFStream, ignoreCancelStream, memStream, releaseStream, roundResult (+7 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "speexdsp_cgo_test.go"
Cohesion: 0.35
Nodes (15): benchmarkSignal(), erleDB(), rms(), rmsDB(), runCanceller(), msToSamples(), echoOptions(), TestCalibrationStall() (+7 more)

### Community 93 - "wailsJournalHost"
Cohesion: 0.21
Nodes (6): appEmitter, fakeJournalScreens, journalWorkArea, wailsJournalHost, clampJournalBounds(), TestClampJournalBounds()

### Community 94 - "journalAdapter"
Cohesion: 0.36
Nodes (4): journalAdapter, journalOpener, newJournalAdapter(), TestJournalAdapterGetJournalInfoWithoutReader()

### Community 95 - "voice_session_test.go"
Cohesion: 0.19
Nodes (22): Event, capturingSession(), eventNames(), listeningSession(), newSession(), speakingSession(), TestInterruptionDecisionValidate(), TestNewVoiceSession() (+14 more)

### Community 96 - "capturePipeline"
Cohesion: 0.14
Nodes (10): captureEchoStage, captureFramer, capturePipeline, Resampler, newCaptureFramer(), segmentLevel(), TestSegmentLevel(), micLevelFromSamples() (+2 more)

### Community 97 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 98 - "fakePreferences"
Cohesion: 0.09
Nodes (11): contextWindow(), withContextError(), fakeArbiter, fakePreferences, Arbiter, normalizeArbiterResult(), newFakePreferences(), ArbiterConfig (+3 more)

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - "SpeechUsageEntry"
Cohesion: 0.21
Nodes (8): blockingUsageRecorder, recordingVoiceUsage, usageOutcomeFromVoice(), decisionOutcome(), DecisionUsageEntry, SpeechUsageEntry, UsageKind, UsageOutcome

### Community 102 - "Service"
Cohesion: 0.10
Nodes (19): conversationLock, generation, recordedUsageCall, recordingUsageRecorder, SendMessageCommand, SendUserMessagesCommand, ConversationID, effectiveSystemPrompt() (+11 more)

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.26
Nodes (12): itoa(), newCountingDialogueStream(), TestPhraseQueueBackpressure(), Option, TestNewServiceValidation(), WithArbiterTimeout(), WithCaptureBufferCapacity(), WithClock() (+4 more)

### Community 104 - "AudioChunk"
Cohesion: 0.22
Nodes (5): newClipStream(), fakeClipStream, clipStream, streamRecvResult, AudioChunk

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "Resample"
Cohesion: 0.08
Nodes (43): PlaybackConverter, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip(), Upmix() (+35 more)

### Community 107 - ".stateNamesAfter"
Cohesion: 0.26
Nodes (9): TestReplyFailures(), TestTTSAndPlaybackFailures(), containsState(), engineIDs(), TestDiscardShortSpeech(), TestEmptyTranscriptIsNoSpeech(), TestHappyPathVoiceTurn(), TestTranscriptionFailures() (+1 more)

### Community 108 - "journalStream.ts"
Cohesion: 0.12
Nodes (20): formatClockTime(), ParsedJournalLine, JournalLineItem, isMissingFileError(), JOURNAL_BACKFILL_CHUNK_BYTES, JOURNAL_LIVE_CHUNK_BYTES, JOURNAL_PARSE_SLICE_LINES, JOURNAL_PAUSE_MAX_BYTES (+12 more)

### Community 109 - "e2eSink"
Cohesion: 0.13
Nodes (6): blockingSink, panicOnceSink, VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 110 - "VoiceSession"
Cohesion: 0.25
Nodes (5): testClock, VoiceSession, VoiceState, fixedClock(), TestVoiceSessionTransitionMatrix()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "NewConversationID"
Cohesion: 0.10
Nodes (29): dialogueAdapter, mapDialogueError(), seedConversation(), NewConversationID(), NewMessageID(), ParseConversationID(), ParseMessageID(), TestNewIDs() (+21 more)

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

### Community 118 - "testSignal"
Cohesion: 0.29
Nodes (10): Frame, Framer, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush(), TestFramerReset(), TestFramerWrite(), testSignal() (+2 more)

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

### Community 125 - "New"
Cohesion: 0.17
Nodes (10): TestExcludeMessagesNilAndEmpty(), CanonicalLevel(), canonicalSlogLevel(), New(), newLevel(), parseLevel(), slogLevel(), TestLevelSetterAcceptsCanonicalForms() (+2 more)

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

### Community 134 - "Outcome"
Cohesion: 0.18
Nodes (9): fromUsageRecordRow(), toUsageInsertRow(), Outcome, UsageOutcome, usageOutcomeFromConversation(), modelStepOutcome(), toolStepOutcome(), usageInsertRow (+1 more)

### Community 135 - "go_pkg_context"
Cohesion: 0.07
Nodes (14): Capabilities, SecretResolver, isSlogAttrConstructor(), reservedKeyViolations(), slogImportNames(), TestNoReservedSlogAttrKeys(), copyFloatPtr(), copyInts() (+6 more)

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
Cohesion: 0.04
Nodes (43): mapReadError(), New(), newBackend(), TestNonWindowsBackendUnavailable(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef() (+35 more)

### Community 147 - "usageAdapter"
Cohesion: 0.14
Nodes (16): usageAdapter, Kind, UsageKind, clonePricing(), newUsageAdapter(), usageKindFromConversation(), Option, Service (+8 more)

### Community 148 - "newTestEnv"
Cohesion: 0.11
Nodes (46): TestCaptureResampleAndDownmix(), TestRepeatedCyclesNoGoroutineLeak(), TestVolumeWhileUnavailableAndStopIdempotent(), TestPlaybackReferenceNilWithoutAEC(), TestBargeInToggleResetsVADAndSegmenter(), TestDefaultArbiterTimeout(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(), TestEventsAfterReplyTerminalAreIgnored() (+38 more)

### Community 149 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.19
Nodes (6): e2eVAD, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter()

### Community 150 - "StatsResizeHandle"
Cohesion: 0.38
Nodes (4): StatsResizeHandle(), handleLostPointerCapture(), restoreBody(), stopDrag()

### Community 151 - "net/http.Response"
Cohesion: 0.12
Nodes (16): headerTransport, mapStatusError(), captureSTTRequest(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit() (+8 more)

### Community 152 - "ExcludeMessages"
Cohesion: 0.26
Nodes (8): lockedBuffer, ExcludeMessages(), decodeBufferRecords(), newJSONBufferLogger(), TestExcludeMessages(), TestExcludeMessagesDelegatesLevelControl(), TestExcludeMessagesKeepsOtherMessagesAtAllLevels(), TestExcludeMessagesPreservesAttrsAndGroups()

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 154 - "JournalBounds"
Cohesion: 0.31
Nodes (3): fakeJournalOpener, TestJournalServiceOpenJournal(), JournalBounds

### Community 156 - "sync.Mutex"
Cohesion: 0.11
Nodes (9): countingDialogueStream, replyOrErr, sequenceReplyStream, trackingReplyStream, e2eDialogueStream, DialogueEvent, fakeEmitter, panicOnceEmitter (+1 more)

### Community 157 - "readJSONRecords"
Cohesion: 0.33
Nodes (11): TestExcludeMessagesOnFanoutLogger(), captureStderr(), logAllLevels(), readJSONRecords(), recordMessages(), TestLevelHandleSharedLive(), TestLevelSetterRejectsInvalidAndLeavesLevelUnchanged(), TestNewStderrLevels() (+3 more)

### Community 158 - "Record"
Cohesion: 0.30
Nodes (6): fakeRepo, recordingUsageRepo, Record, estimateCost(), roundedMicros(), UsageRepository

### Community 159 - "fakeStore"
Cohesion: 0.14
Nodes (6): dialogueMemStore, newDialogueMemStore(), newTestDialogueAdapter(), TestDialogueAdapter(), fakeStore, ConversationSummary

### Community 160 - "domain/usage_test.go"
Cohesion: 0.26
Nodes (14): MessageCosts(), NewRecord(), baseRecord(), floatPtr(), int64Ptr(), TestMessageCosts(), TestMessageCostsRoundingKeepsComponentsSummingToTotal(), TestNewRecordCostMath() (+6 more)

### Community 162 - "normalizeJournalTail"
Cohesion: 0.21
Nodes (9): booleanOr(), nonNegativeNumberOr(), normalizeJournalBatch(), normalizeJournalInfo(), normalizeJournalSource(), normalizeJournalTail(), normalizeRecordingLevel(), normalizeRecordingLevelResult() (+1 more)

### Community 163 - "findRepoFile"
Cohesion: 0.15
Nodes (16): callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), TestEnvironmentCloseIsIdempotent(), TestEnvironmentInitializeIsIdempotent(), TestMain(), TestModelFileChecksum() (+8 more)

### Community 164 - "fakeDialogue"
Cohesion: 0.17
Nodes (7): controlledDialogueReply, dialogueRequest, fakeConversation, fakeDialogue, replyRun, replyScript, newFakeDialogue()

### Community 165 - "loadVoiceService"
Cohesion: 0.29
Nodes (4): loadVoiceService(), normalizeAudioDevice(), voiceBindingsAvailable(), voiceCall()

### Community 166 - "ReplyEvent"
Cohesion: 0.11
Nodes (12): blockingChatStream, ReplyEvent, ReplyEventKind, replyStream, newReplyStream(), sendAndCollectAsync(), TestReplyStreamCancelWhileEmitBlocked(), TestReplyStreamCloseDropsNonTerminalWhenFull() (+4 more)

### Community 167 - "NewService"
Cohesion: 0.39
Nodes (8): newFakeStore(), TestRecoverInterruptedGenerations(), TestRecoverInterruptedGenerationsErrors(), NewService(), TestSendMessageDirective(), TestSendMessageErrors(), newMemStore(), TestToolRegistryCreatedOnce()

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

### Community 173 - ".TranscriptReady"
Cohesion: 0.16
Nodes (18): sttResult, SpeechSegment, SpeechSegmentCaptured, Transcript, NewSpeechSegment(), NewTranscript(), TestNewSpeechSegment(), TestNewTranscript() (+10 more)

### Community 174 - "loadChatService"
Cohesion: 0.25
Nodes (3): loadChatService(), normalizeConversation(), normalizeMessage()

### Community 176 - "settingsStore.ts"
Cohesion: 0.31
Nodes (6): UpdateDefaultModelArgs, hasUpdates(), PendingUpdates, SETTINGS_SAVE_DEBOUNCE_MS, SettingsState, useSettingsStore

### Community 178 - ".ReadJournalSince"
Cohesion: 0.29
Nodes (4): TestJournalAdapterReadErrors(), normalizeSinceBytes(), JournalBatch, JournalSinceRequest

### Community 179 - "MessageCost"
Cohesion: 0.36
Nodes (5): CostBreakdown, MessageCost, allocateCostBreakdown(), recordCostBreakdown(), fakeCostBackend

### Community 180 - "TestVoiceServiceGetVoiceStatus"
Cohesion: 0.40
Nodes (3): boolText(), floatText(), TestVoiceServiceGetVoiceStatus()

### Community 181 - "fakeJournalBackend"
Cohesion: 0.36
Nodes (5): fakeJournalBackend, JournalInfo, JournalTail, JournalTailRequest, RecordingLevelResult

### Community 183 - "resolveLibraryPath"
Cohesion: 0.39
Nodes (8): setExecutablePath(), TestResolveRuntimeLibraryErrors(), TestResolveRuntimeLibraryFromExecutableDirectory(), TestResolveRuntimeLibraryIgnoresWorkingDirectory(), TestResolveRuntimeLibraryUsesArgumentAndEnvironment(), defaultLibraryName(), existingFile(), resolveLibraryPath()

### Community 185 - "mapDialogueEventKind"
Cohesion: 0.33
Nodes (4): dialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind(), DialogueEventKind

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 597 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **20 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `Profile`, `VoiceBackend`, `Service`, `voice/app/fakes_test.go`, `VoiceSessionID`, `context.Context`, `fakePlaybackStream`, `time.Duration`, `SynthesizeRequest`, `DialogueStream`, `ReferenceRing`, `go_pkg_context`, `newTestCaptureStream`, `eventBuffer`, `sentence.go`, `capturePipeline`, `fakePreferences`, `SpeechUsageEntry`, `VoiceSession`, `gatedSink`, `AudioDevices`, `sync.Mutex`, `.TranscriptReady`?**
  _High betweenness centrality (0.035) - this node is a cross-community bridge._
- **Are the 115 inferred relationships involving `newTestEnv()` (e.g. with `TestCaptureBufferDropsFramesAndCountsLoss()` and `TestCaptureResampleAndDownmix()`) actually correct?**
  _`newTestEnv()` has 115 INFERRED edges - model-reasoned connections that need verification._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.050778050778050775 - nodes in this community are weakly interconnected._
- **Why does `capturePipeline` connect `capturePipeline` to `Service`, `voice/app/fakes_test.go`, `context.Context`, `NewSegmenter`, `fakeCaptureStream`, `Service`, `VoiceActivityDetector`, `ReferenceRing`, `newTestCaptureStream`, `testSignal`, `sync.Mutex`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._
- **Should `voice/ports/ports.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09961777353081701 - nodes in this community are weakly interconnected._
- **Why does `ChatChunk` connect `ChatChunk` to `collect`, `go_pkg_context`, `planRequestBudget`, `Service`, `ReplyEvent`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._