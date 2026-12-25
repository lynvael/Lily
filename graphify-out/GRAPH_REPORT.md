# Graph Report - Lily  (2026-12-26)

## Corpus Check
- 346 files · ~413,731 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 5224 nodes · 20165 edges · 182 communities (163 shown, 19 thin omitted)
- Extraction: 82% EXTRACTED · 18% INFERRED · 0% AMBIGUOUS · INFERRED: 3728 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `26c145e3`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice/ports/ports.go
- settings/app/service_test.go
- ReplyStats
- ProfileID
- Registry
- voice/ports/ports.go
- llm/openai/openai_test.go
- createWailsBackend
- Settings
- wailsBackend.ts
- testing.T
- Conversation
- VoiceBackend
- mockBackend.ts
- fakeSTTFactory
- setupWithOptions
- Service
- recordingSink
- collect
- .waitFor
- EngineType
- EngineType
- fakeStore
- logging_test.go
- conversation/app/service_test.go
- DecodeWAV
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
- Button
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
- buildModel
- profilesStore.ts
- newFixture
- .OpenCapture
- sync.Once
- align_test.go
- align.go
- fakeDecisionModel
- sequenceSink
- sampleQueue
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
- fakeSettingsBackend
- .Open
- sentence.go
- logfile_test.go
- statsFormat.ts
- ChatChunk
- components.json
- speexdsp_cgo_test.go
- fakeVADFactory
- journalAdapter
- voice_session_test.go
- capturePipeline
- listDevices
- ArbiterConfig
- updates
- playbackStream
- SpeechUsageEntry
- Service
- TestPhraseQueueBackpressure
- AudioChunk
- build.sh
- Resample
- DecisionModel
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
- newVoiceBackend
- SettingsServiceModule
- rules
- exclusions
- includes
- Summarize
- linters
- testStore
- fetch:onnxruntime
- vite-env.d.ts
- conversation-boundaries
- conversation-domain-isolation
- domain-purity
- engines-purity
- platform-purity
- VoiceReplyCancelledEvent
- .SpeechEnded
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
- Kind
- monitor_test.go
- TestAECEndToEndWithRealAdapter
- StatsResizeHandle
- net/http.Response
- VoiceReplyDoneEvent
- DialogueSummary
- JournalBounds
- AudioDevices
- sync.Mutex
- Reader
- Record
- ConversationSummary
- domain/usage_test.go
- VoiceReplyDeltaEvent
- normalizeJournalTail
- findRepoFile
- sync.Mutex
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
- .SetVolume
- normalizeProfile
- TestVoiceServiceGetVoiceStatus
- SettingsUpdated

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
- `buildMultipart()` --references--> `TranscribeRequest`  [EXTRACTED]
  adapters/stt/openai/openai.go → internal/voice/ports/ports.go
- `validTranscribeRequest()` --references--> `TranscribeRequest`  [EXTRACTED]
  adapters/stt/openai/openai_test.go → internal/voice/ports/ports.go
- `mustUsageRecord()` --references--> `Record`  [EXTRACTED]
  adapters/persistence/sqlite/usage_repository_test.go → internal/usage/domain/usage.go
- `parseTokenUsage()` --references--> `TokenUsage`  [EXTRACTED]
  adapters/llm/openai/sse.go → internal/conversation/ports/ports.go
- `runCanceller()` --references--> `EchoStats`  [EXTRACTED]
  adapters/aec/speexdsp/fixture_cgo_test.go → internal/voice/ports/echo.go

## Import Cycles
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/stream_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/stream_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/ui/stats_service_test.go -> internal/ui/voice_service_test.go -> internal/ui/stats_service_test.go`
- 2-file cycle: `internal/voice/domain/speech_test.go -> internal/voice/domain/voice_session_test.go -> internal/voice/domain/speech_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/ui/services_test.go -> internal/ui/stats_service_test.go -> internal/ui/services_test.go`
- 2-file cycle: `internal/ui/services_test.go -> internal/ui/voice_service_test.go -> internal/ui/services_test.go`

## Communities (182 total, 19 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.05
Nodes (66): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+58 more)

### Community 1 - "voice/ports/ports.go"
Cohesion: 0.08
Nodes (43): floatPtr(), paramSpecs(), parseContextWindow(), paramsFromDomain(), paramSpecs(), floatSpecPtr(), paramSpecs(), TestValidateProfile() (+35 more)

### Community 2 - "settings/app/service_test.go"
Cohesion: 0.07
Nodes (54): fakeSecretStore, testService, newUsageAdapterFixture(), TestUsageAdapterMappingErrorsAndRepoFailure(), TestUsageAdapterSpeechAndDecision(), discardLogger(), newTestSettingsService(), TestRegistryFactoryResolvesProfile() (+46 more)

### Community 3 - "ReplyStats"
Cohesion: 0.11
Nodes (25): getConversation(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps(), loadMessageStats(), restoreMessageStats(), statsStepDuration() (+17 more)

### Community 4 - "ProfileID"
Cohesion: 0.19
Nodes (12): fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory, ProfileID, TestProfileJSONIgnoresLegacySecretRef() (+4 more)

### Community 5 - "Registry"
Cohesion: 0.07
Nodes (36): DecisionDescriptor(), floatPtr(), TestDecisionDescriptor(), LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), STTDescriptor(), TestSTTDescriptor() (+28 more)

### Community 6 - "voice/ports/ports.go"
Cohesion: 0.13
Nodes (17): Dependencies, voiceDependencies, WithUsageRecorder(), ContextWindowReporter, UsageRecorder, ActiveAudioProfiles, AudioDeviceLister, AudioInput (+9 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.06
Nodes (62): buildRequestBody(), Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler() (+54 more)

### Community 8 - "createWailsBackend"
Cohesion: 0.10
Nodes (5): createWailsBackend(), loadSettingsService(), normalizeSecretStatus(), normalizeSettings(), settingsCall()

### Community 9 - "Settings"
Cohesion: 0.09
Nodes (32): sampleSettings(), TestStoreSaveOverwrites(), Settings, cleanupMissingReferences(), fakeStore, storedSettings(), TestServiceDeleteProfileInUse(), TestServiceLoadCleansMissingReferences() (+24 more)

### Community 10 - "wailsBackend.ts"
Cohesion: 0.08
Nodes (30): InterruptionDecision, chatServiceModules, ConversationCreatedPayload, firstLoader(), journalBindingsAvailable(), journalCall(), journalServiceModules, loadJournalService() (+22 more)

### Community 11 - "testing.T"
Cohesion: 0.04
Nodes (74): TestDefaultPrompts(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles(), TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(), TestProfileStoreSaveEmptyCatalog() (+66 more)

### Community 12 - "Conversation"
Cohesion: 0.08
Nodes (39): parseRole(), parseStatus(), restoreMessage(), syncMessages(), upsertConversation(), syncMessageStats(), memStore, Conversation (+31 more)

### Community 13 - "VoiceBackend"
Cohesion: 0.16
Nodes (4): VoiceStatus, unavailableVoiceBackend, TestUnavailableVoiceBackend(), fakeVoiceBackend

### Community 14 - "mockBackend.ts"
Cohesion: 0.03
Nodes (49): ContextOccupancy, Conversation, ConversationCreatedEvent, ConversationSummary, Message, ReplyEventDTO, Settings, TokenStats (+41 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.15
Nodes (8): fakeSTTFactory, fakeTranscriber, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest, Transcript

### Community 16 - "setupWithOptions"
Cohesion: 0.40
Nodes (14): Option, setupWithOptions(), WithClock(), WithUsageRecorder(), newTestClock(), terminalEvent(), TestSendMessageBudgetFailureHasNoStatsOrEntries(), TestSendMessageCancelledMidStreamRecordsStats() (+6 more)

### Community 17 - "Service"
Cohesion: 0.09
Nodes (8): enableState, generation, micMonitorMode, micMonitorRun, micMonitorState, openedCapture, microphoneUnavailable(), CaptureStream

### Community 19 - "collect"
Cohesion: 0.30
Nodes (19): newRequestsRecorder(), scriptedToolCallChunk(), kinds(), TestSendMessageToolDefinitions(), TestSendMessageToolLoopAccumulatesMultipleCalls(), TestSendMessageToolLoopCancelBetweenRounds(), TestSendMessageToolLoopCancelDuringToolExecute(), TestSendMessageToolLoopEmptyFinalText() (+11 more)

### Community 20 - ".waitFor"
Cohesion: 0.11
Nodes (65): transcriptScript, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInFalseDropsFramesDuringSpeaking(), TestBargeInNoSpeechKeepsReply() (+57 more)

### Community 21 - "EngineType"
Cohesion: 0.09
Nodes (22): EngineID, validateSecretRef(), decodeProfileParams(), degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend() (+14 more)

### Community 22 - "EngineType"
Cohesion: 0.09
Nodes (12): fakeEngineCatalog, ProfileInUseError, ProfileUsage, fakeEngineCatalog, profileLookup, registryFactory, Descriptor, EngineType (+4 more)

### Community 23 - "fakeStore"
Cohesion: 0.08
Nodes (14): eventRecordingStore, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyFailed, AssistantReplyStarted, ConversationCreated, UserMessageAdded, fakeStore (+6 more)

### Community 24 - "logging_test.go"
Cohesion: 0.08
Nodes (39): lockedBuffer, ExcludeMessages(), decodeBufferRecords(), newJSONBufferLogger(), TestExcludeMessages(), TestExcludeMessagesDelegatesLevelControl(), TestExcludeMessagesKeepsOtherMessagesAtAllLevels(), TestExcludeMessagesNilAndEmpty() (+31 more)

### Community 25 - "conversation/app/service_test.go"
Cohesion: 0.22
Nodes (24): createConversation(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation(), TestListConversations() (+16 more)

### Community 26 - "DecodeWAV"
Cohesion: 0.16
Nodes (16): Clip, wavChunk, wavSpec, clampSample(), decodeFloat32(), decodePCM16(), DecodeWAV(), parseWAVFmt() (+8 more)

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (41): devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5, @tailwindcss/vite@^4.3.5 (+33 more)

### Community 28 - "go_pkg_github_com_stretchr_testify_require"
Cohesion: 0.09
Nodes (41): findAnswer(), hasRejectionPhrase(), mapBadRequestError(), mapStatusError(), rejectsStreamOptions(), rejectsTools(), toMessageDTO(), toToolDTO() (+33 more)

### Community 29 - "captureLogHandler"
Cohesion: 0.11
Nodes (7): capturedLogRecord, captureLogHandler, CanonicalLevel(), canonicalSlogLevel(), slogLevel(), fanoutHandler, filterHandler

### Community 30 - "config/config_test.go"
Cohesion: 0.08
Nodes (39): Config, scalarConfig, staticProvider, writeFileAtomic(), ConfigFilePath(), DefaultConfigDir(), EnvFilePath(), envLogLevel() (+31 more)

### Community 31 - "VoiceSessionID"
Cohesion: 0.06
Nodes (28): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+20 more)

### Community 32 - "ModelProfile"
Cohesion: 0.24
Nodes (7): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, testProfile(), ProfileProvider

### Community 33 - "New"
Cohesion: 0.09
Nodes (53): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), normalizeLanguage(), normalizeParams(), resolveFormat(), responseFormatOrDefault() (+45 more)

### Community 34 - "db_test.go"
Cohesion: 0.14
Nodes (29): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+21 more)

### Community 36 - "speexdsp/config.go"
Cohesion: 0.17
Nodes (21): defaultConfig(), NewFactory(), TestFactoryConfigValidation(), TestFactoryDefaults(), TestNewRequestValidation(), WithDenoise(), WithEchoSuppress(), WithFilterMs() (+13 more)

### Community 37 - "context.Context"
Cohesion: 0.04
Nodes (17): staticSecrets, staticSecrets, fakePreferences, e2ePrefs, fakeSecretStore, settingsAudioProfiles, shutdownWatcher, failingSecrets (+9 more)

### Community 38 - ".disableMic"
Cohesion: 0.11
Nodes (38): fakeEchoCanceller, fakeEchoFactory, testEnv, TestCaptureBufferDropsFramesAndCountsLoss(), newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange() (+30 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.06
Nodes (16): fakeAudioOutput, fakePlaybackStream, playbackReference, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream() (+8 more)

### Community 40 - "sync.Mutex"
Cohesion: 0.33
Nodes (6): VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 41 - "NewSegmenter"
Cohesion: 0.16
Nodes (19): ProcessResult, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), NewSegmenter(), samplesDuration() (+11 more)

### Community 42 - "journalFormat.ts"
Cohesion: 0.04
Nodes (85): copyTextToClipboard(), JournalDetail(), JournalDetailProps, JournalFooter(), JournalFooterProps, Separator(), detailHeaderMessage(), detailHeaderTime() (+77 more)

### Community 43 - "VoiceBackend"
Cohesion: 0.20
Nodes (8): NewVoiceService(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic(), TestVoiceServiceGetAudioDevices(), TestVoiceServiceMicMonitor(), TestVoiceServiceSetVolume(), VoiceBackend, VoiceService

### Community 44 - "New"
Cohesion: 0.14
Nodes (29): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), normalizeLanguage(), resolveLanguage(), captureSTTRequest() (+21 more)

### Community 45 - "go_pkg_context"
Cohesion: 0.28
Nodes (11): contextAwareStream, createConversationResult, TestEventBufferSize(), repeat(), ContextWindowReporter, TestChatServiceTerminalEventNilStatsOmitted(), conversationRow, messageUpsert (+3 more)

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (39): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+31 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.20
Nodes (18): decodePlaybackF32(), TestPlaybackSourceFillNoAllocs(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext() (+10 more)

### Community 49 - "Button"
Cohesion: 0.06
Nodes (53): ADR-0006, dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1 (+45 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.11
Nodes (8): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest

### Community 51 - "backend.ts"
Cohesion: 0.05
Nodes (36): MicButton(), useVoiceEvents(), DECISION_LABEL, STATE_LABEL, VoiceIndicator(), AudioDevice, AudioDevices, CostBreakdown (+28 more)

### Community 52 - "Service"
Cohesion: 0.12
Nodes (7): captureAttempt, ensurePlaybackResult, turnFailure, turnState, Service, errorText(), replyFailureText()

### Community 53 - "New"
Cohesion: 0.12
Nodes (31): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest() (+23 more)

### Community 54 - "time.Duration"
Cohesion: 0.12
Nodes (23): config, config, NewTranscriber(), WithLogger(), NewSynthesizer(), parseParams(), WithLogger(), config (+15 more)

### Community 55 - "planRequestBudget"
Cohesion: 0.05
Nodes (58): AppTool, createConversationTool, fakeTool, memTool, overlayRegistry, pendingToolCall, requestBudget, toolCallAccumulator (+50 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.12
Nodes (10): fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, RequestError(), TestRequestError(), newFakeTTSFactory(), AudioClip (+2 more)

### Community 57 - "ProfileCatalog"
Cohesion: 0.06
Nodes (42): TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), NewProfileStore(), sampleCatalog(), TestProfileStoreRoundTrip(), TestProfileStoreSaveCreatesDirectory(), TestProfileStoreSaveFailureLeavesNoTempAndKeepsPath() (+34 more)

### Community 58 - "sileroonnx/model.go"
Cohesion: 0.28
Nodes (11): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+3 more)

### Community 59 - "JournalApp.tsx"
Cohesion: 0.11
Nodes (23): handleOpenJournal(), JournalApp(), storedThemeIsDark(), useJournalThemeSync(), clampJournalBounds(), JOURNAL_BOUNDS_STORAGE_KEY, JOURNAL_DEFAULT_HEIGHT, JOURNAL_DEFAULT_WIDTH (+15 more)

### Community 60 - "newTestDB"
Cohesion: 0.26
Nodes (33): NewConversationRepository(), assertConversationStored(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage() (+25 more)

### Community 61 - "setupWindowed"
Cohesion: 0.32
Nodes (12): compactProfile(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetDropsTools(), TestSendMessageContextBudgetFailsBeforeStream(), TestSendMessageContextBudgetSystemPromptTooLarge() (+4 more)

### Community 62 - "requireORT"
Cohesion: 0.09
Nodes (23): NewFactory(), cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames() (+15 more)

### Community 63 - "buildModel"
Cohesion: 0.25
Nodes (23): buildModel(), testConfig(), TestDecisionModelBadRequestSnippet(), TestDecisionModelBodyTooLarge(), TestDecisionModelCloseIdempotent(), TestDecisionModelContextAlreadyCanceled(), TestDecisionModelContextTimeout(), TestDecisionModelEndpointWithPath() (+15 more)

### Community 64 - "profilesStore.ts"
Cohesion: 0.16
Nodes (15): MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions, ProfileFormProps, EngineProfile (+7 more)

### Community 65 - "newFixture"
Cohesion: 0.17
Nodes (28): New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors() (+20 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.10
Nodes (15): newSSEStream(), decodePCM16Mono(), newPCMStream(), pcmBytesToSamples(), blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody() (+7 more)

### Community 68 - "align_test.go"
Cohesion: 0.35
Nodes (21): defaultAlignConfig(), newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband() (+13 more)

### Community 69 - "align.go"
Cohesion: 0.20
Nodes (12): absInt(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration(), scratchBuffer(), TestSampleHistoryCopyLast() (+4 more)

### Community 70 - "fakeDecisionModel"
Cohesion: 0.16
Nodes (14): containsOption(), derefInt(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), validateRequest(), fakeDecisionModel, DecisionModel (+6 more)

### Community 71 - "sequenceSink"
Cohesion: 0.14
Nodes (3): countingSink, sequenceSink, VoiceReplyFailedEvent

### Community 72 - "sampleQueue"
Cohesion: 0.26
Nodes (4): captureSource, emptyWaiter, playbackSource, sampleQueue

### Community 73 - "NoiseSuppression"
Cohesion: 0.14
Nodes (6): suppressionFor(), TestSuppressionMapping(), echoCancellerSnapshot, NoiseSuppression, Canceller, suppressionSettings

### Community 74 - "ReferenceRing"
Cohesion: 0.21
Nodes (15): ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate(), TestReferenceReaderUnderrunIsSilence() (+7 more)

### Community 75 - "controlledReplyStream"
Cohesion: 0.22
Nodes (7): controlledReplyStream, turnFailureKind, newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestReplyEventsEmptyAndFailed(), ArbiterDecision

### Community 76 - "ProfileForm.tsx"
Cohesion: 0.07
Nodes (55): Input(), Label(), Select(), SelectContent(), SelectItem(), SelectScrollDownButton(), SelectScrollUpButton(), SelectTrigger() (+47 more)

### Community 77 - "go_pkg_context"
Cohesion: 0.21
Nodes (7): MicLevelSink, splitterWrite, isClosingRune(), isTerminator(), phraseEnd(), zeroReader, RenderReference

### Community 78 - "EventSink"
Cohesion: 0.15
Nodes (8): fakeEventSpool, deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueueNilSpoolFallback(), TestEventQueuePriorityEviction(), TestEventQueueSpoolErrors()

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
Cohesion: 0.16
Nodes (17): captureDataProc(), captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames() (+9 more)

### Community 84 - "eventBuffer"
Cohesion: 0.21
Nodes (5): eventBuffer, newEventBuffer(), isPriorityEvent(), TestIsPriorityEvent(), EventSpool

### Community 85 - "fakeSettingsBackend"
Cohesion: 0.05
Nodes (24): DefaultModelPatch, GenerationParamsPatch, main(), registerEvents(), Run(), TestRunWithCanceledContextReturnsCleanly(), ptr(), TestSettingsServiceGetSettings() (+16 more)

### Community 86 - ".Open"
Cohesion: 0.07
Nodes (22): appEmitter, fakeJournalScreens, fakeJournalWindow, fakeJournalWindows, fakeMainWindow, journalMainWindow, journalScreenProvider, journalWindowHandle (+14 more)

### Community 87 - "sentence.go"
Cohesion: 0.14
Nodes (14): hookDialogue, SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), NewSentenceSplitter(), TestDefaultSentenceSplitterBuffersShortReply(), TestDefaultSentenceSplitterLimit() (+6 more)

### Community 88 - "logfile_test.go"
Cohesion: 0.18
Nodes (30): NewReader(), normalizeSinceBytes(), normalizeTailLimits(), splitLines(), testReader(), TestReaderInvalidSource(), TestReaderLegacyTextPassedThroughVerbatim(), TestReaderMissingFileReturnsNotExist() (+22 more)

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
Cohesion: 0.31
Nodes (14): benchmarkSignal(), erleDB(), rms(), rmsDB(), runCanceller(), echoOptions(), TestCalibrationStall(), TestCancellerEchoSuppression() (+6 more)

### Community 94 - "journalAdapter"
Cohesion: 0.15
Nodes (12): journalAdapter, journalOpener, newJournalAdapter(), TestJournalAdapterGetJournalInfoWithoutReader(), TestJournalAdapterReadErrors(), fakeJournalBackend, JournalBatch, JournalInfo (+4 more)

### Community 95 - "voice_session_test.go"
Cohesion: 0.27
Nodes (19): bargeInCapturingSession(), bargeInTranscribingSession(), capturingSession(), eventNames(), listeningSession(), newSession(), speakingSession(), TestInterruptionDecisionValidate() (+11 more)

### Community 96 - "capturePipeline"
Cohesion: 0.11
Nodes (17): captureEchoStage, captureFramer, capturePipeline, Frame, Framer, Resampler, NewFramer(), TestFramerAppendsToDestination() (+9 more)

### Community 97 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 98 - "ArbiterConfig"
Cohesion: 0.26
Nodes (6): fakeArbiter, normalizeArbiterResult(), ArbiterConfig, ArbiterInput, ArbiterResult, InterruptionArbiter

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - "SpeechUsageEntry"
Cohesion: 0.15
Nodes (14): blockingUsageRecorder, recordingVoiceUsage, usageAdapter, clonePricing(), newUsageAdapter(), usageOutcomeFromVoice(), Service, NewRecordID() (+6 more)

### Community 102 - "Service"
Cohesion: 0.08
Nodes (26): conversationLock, recordedUsageCall, recordingUsageRecorder, SendMessageCommand, SendUserMessagesCommand, ConversationID, UsageOutcome, TestUsageAdapterRecordUsageMapsPricingAndTool() (+18 more)

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.16
Nodes (17): containsFloat(), itoa(), newCountingDialogueStream(), TestInitialVolumeAndLiveSetVolume(), TestPhraseQueueBackpressure(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(), TestSinkPanicIsRecovered(), Option (+9 more)

### Community 104 - "AudioChunk"
Cohesion: 0.22
Nodes (5): newClipStream(), fakeClipStream, clipStream, streamRecvResult, AudioChunk

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "Resample"
Cohesion: 0.07
Nodes (45): PlaybackConverter, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip(), Upmix() (+37 more)

### Community 107 - "DecisionModel"
Cohesion: 0.17
Nodes (10): contextWindow(), withContextError(), ValidateDecisionProfile(), NewDecisionModel(), TestDecisionModelContextWindow(), TestNewDecisionModelInvalidProfile(), testProfile(), TestValidateDecisionProfile() (+2 more)

### Community 108 - "journalStream.ts"
Cohesion: 0.11
Nodes (22): formatClockTime(), ParsedJournalLine, JournalLineItem, isMissingFileError(), JOURNAL_BACKFILL_CHUNK_BYTES, JOURNAL_LIVE_CHUNK_BYTES, JOURNAL_PARSE_SLICE_LINES, JOURNAL_PAUSE_MAX_BYTES (+14 more)

### Community 109 - "e2eSink"
Cohesion: 0.14
Nodes (7): blockingSink, EventSink, panicOnceSink, VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 110 - "VoiceSession"
Cohesion: 0.24
Nodes (6): testClock, VoiceSession, VoiceState, fixedClock(), TestVoiceSessionInvalidTransitionMessage(), TestVoiceSessionTransitionMatrix()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "NewConversationID"
Cohesion: 0.10
Nodes (29): dialogueAdapter, MessageCost, mapDialogueError(), NewConversationID(), NewMessageID(), ParseConversationID(), TestNewIDs(), errorText() (+21 more)

### Community 114 - "Pricing"
Cohesion: 0.28
Nodes (7): Pricing, cloneFloat(), ParsePricing(), ptr(), TestParsePricing(), TestPricingIsEmptyAndClone(), validatePricing()

### Community 115 - "arbiter.go"
Cohesion: 0.20
Nodes (17): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+9 more)

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 118 - "newVoiceBackend"
Cohesion: 0.36
Nodes (8): voiceCloser, newVoiceBackend(), TestNewVoiceBackendFallsBackWithoutONNXRuntime(), clampVolume(), newUnavailableVoiceBackend(), newVoiceBackend(), TestNewVoiceBackendWithoutCgo(), readPlaybackVolume()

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

### Community 125 - "testStore"
Cohesion: 0.14
Nodes (15): New(), testStore(), TestStoreLoadExplicitNoiseSuppressionFalseZeroKept(), TestStoreLoadExplicitTTSPhraseLimitKept(), TestStoreLoadInvalidJSON(), TestStoreLoadInvalidSettings(), TestStoreLoadInvalidVoiceFields(), TestStoreLoadLegacyFileDefaults() (+7 more)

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

### Community 134 - ".SpeechEnded"
Cohesion: 0.39
Nodes (5): SpeechSegment, NewSpeechSegment(), TestNewSpeechSegment(), TestVoiceSessionEventPayloads(), TestVoiceSessionSpeechEndedRejectsInvalidSegment()

### Community 135 - "go_pkg_context"
Cohesion: 0.08
Nodes (7): SecretResolver, isSlogAttrConstructor(), reservedKeyViolations(), slogImportNames(), TestNoReservedSlogAttrKeys(), credentialW, fileOptions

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
Cohesion: 0.06
Nodes (36): mapReadError(), New(), newBackend(), TestNonWindowsBackendUnavailable(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef() (+28 more)

### Community 147 - "Kind"
Cohesion: 0.22
Nodes (10): Kind, UsageKind, usageKindFromConversation(), Option, NewService(), floatPtr(), TestServiceRecord(), TestServiceRecordValidationAndRepoError() (+2 more)

### Community 148 - "monitor_test.go"
Cohesion: 0.16
Nodes (23): TestNewServiceRejectsNonPositiveMicLevelInterval(), micLevelSmooth(), monitorSamples(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelFromSamples(), TestMicLevelIntervalDefault(), TestMicLevelsBypassEventBufferAndSpool() (+15 more)

### Community 149 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.14
Nodes (7): e2eDialogue, e2eVAD, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter()

### Community 150 - "StatsResizeHandle"
Cohesion: 0.38
Nodes (4): StatsResizeHandle(), handleLostPointerCapture(), restoreBody(), stopDrag()

### Community 151 - "net/http.Response"
Cohesion: 0.14
Nodes (14): headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit(), ErrorSnippet() (+6 more)

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 154 - "JournalBounds"
Cohesion: 0.31
Nodes (3): fakeJournalOpener, TestJournalServiceOpenJournal(), JournalBounds

### Community 156 - "sync.Mutex"
Cohesion: 0.38
Nodes (3): fakeEmitter, panicOnceEmitter, recordedEvent

### Community 157 - "Reader"
Cohesion: 0.20
Nodes (6): findNextNewline(), isTransientOpenError(), lastLineBoundary(), readTailLines(), generationEntry, Reader

### Community 158 - "Record"
Cohesion: 0.18
Nodes (10): fromUsageRecordRow(), toUsageInsertRow(), fakeRepo, recordingUsageRepo, Outcome, Record, ValidateRecord(), UsageRepository (+2 more)

### Community 159 - "ConversationSummary"
Cohesion: 0.22
Nodes (5): dialogueMemStore, newDialogueMemStore(), newTestDialogueAdapter(), TestDialogueAdapter(), ConversationSummary

### Community 160 - "domain/usage_test.go"
Cohesion: 0.20
Nodes (17): CostBreakdown, allocateCostBreakdown(), estimateCost(), MessageCosts(), NewRecord(), recordCostBreakdown(), roundedMicros(), baseRecord() (+9 more)

### Community 162 - "normalizeJournalTail"
Cohesion: 0.21
Nodes (9): booleanOr(), nonNegativeNumberOr(), normalizeJournalBatch(), normalizeJournalInfo(), normalizeJournalSource(), normalizeJournalTail(), normalizeRecordingLevel(), normalizeRecordingLevelResult() (+1 more)

### Community 163 - "findRepoFile"
Cohesion: 0.21
Nodes (11): callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), TestEnvironmentCloseIsIdempotent(), TestEnvironmentInitializeIsIdempotent(), TestMain(), TestModelFileChecksum() (+3 more)

### Community 164 - "sync.Mutex"
Cohesion: 0.07
Nodes (17): controlledDialogueReply, countingDialogueStream, dialogueRequest, fakeConversation, fakeDialogue, fakeMessage, fakeReplyStream, replyOrErr (+9 more)

### Community 165 - "loadVoiceService"
Cohesion: 0.29
Nodes (4): loadVoiceService(), normalizeAudioDevice(), voiceBindingsAvailable(), voiceCall()

### Community 166 - "ReplyEvent"
Cohesion: 0.10
Nodes (14): blockingChatStream, ReplyEvent, ReplyEventKind, dialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind(), sendAndCollectAsync(), TestReplyStreamCancelWhileEmitBlocked() (+6 more)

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
Cohesion: 0.19
Nodes (14): sttResult, InterruptionDecision, Transcript, NewTranscript(), TestNewTranscript(), decisionTarget(), arbitratingSession(), testTranscript() (+6 more)

### Community 174 - "loadChatService"
Cohesion: 0.25
Nodes (3): loadChatService(), normalizeConversation(), normalizeMessage()

### Community 176 - "settingsStore.ts"
Cohesion: 0.36
Nodes (6): UpdateDefaultModelArgs, hasUpdates(), PendingUpdates, SETTINGS_SAVE_DEBOUNCE_MS, SettingsState, useSettingsStore

### Community 180 - "TestVoiceServiceGetVoiceStatus"
Cohesion: 0.40
Nodes (3): boolText(), floatText(), TestVoiceServiceGetVoiceStatus()

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 597 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **19 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `ProfileID`, `Registry`, `voice/ports/ports.go`, `VoiceBackend`, `Service`, `VoiceSessionID`, `context.Context`, `fakePlaybackStream`, `time.Duration`, `SynthesizeRequest`, `sampleQueue`, `ReferenceRing`, `go_pkg_context`, `eventBuffer`, `sentence.go`, `capturePipeline`, `ArbiterConfig`, `VoiceSession`, `gatedSink`, `TestAECEndToEndWithRealAdapter`, `AudioDevices`, `sync.Mutex`, `.TranscriptReady`, `.SetVolume`?**
  _High betweenness centrality (0.035) - this node is a cross-community bridge._
- **Are the 115 inferred relationships involving `newTestEnv()` (e.g. with `TestCaptureBufferDropsFramesAndCountsLoss()` and `TestCaptureResampleAndDownmix()`) actually correct?**
  _`newTestEnv()` has 115 INFERRED edges - model-reasoned connections that need verification._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.04706163401815576 - nodes in this community are weakly interconnected._
- **Why does `testEnv` connect `.disableMic` to `ProfileID`, `voice/ports/ports.go`, `testing.T`, `fakeSTTFactory`, `recordingSink`, `.waitFor`, `context.Context`, `fakePlaybackStream`, `fakeCaptureStream`, `SynthesizeRequest`, `controlledReplyStream`, `go_pkg_context`, `EventSink`, `fakeVADFactory`, `ArbiterConfig`, `monitor_test.go`, `AudioDevices`, `sync.Mutex`?**
  _High betweenness centrality (0.019) - this node is a cross-community bridge._
- **Should `voice/ports/ports.go` be split into smaller, more focused modules?**
  _Cohesion score 0.08499894803282138 - nodes in this community are weakly interconnected._
- **Why does `eventBuffer` connect `eventBuffer` to `Service`, `Service`, `time.Duration`, `go_pkg_context`, `e2eSink`, `sync.Mutex`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._