# Graph Report - Lily  (2026-12-24)

## Corpus Check
- 312 files · ~370,111 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 4690 nodes · 18940 edges · 167 communities (151 shown, 16 thin omitted)
- Extraction: 79% EXTRACTED · 21% INFERRED · 0% AMBIGUOUS · INFERRED: 3922 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `a0bab304`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- registry_test.go
- db_test.go
- ConversationID
- ProfileID
- conversation/app/service_test.go
- testEnv
- llm/openai/openai_test.go
- wailsBackend.ts
- Settings
- .Get
- Profile
- fakeFactory
- VoiceBackend
- MockBackend
- fakeSTTFactory
- go_pkg_fmt
- Service
- backend.ts
- newTestEnv
- .waitFor
- bootstrap/secrets.go
- sileroonnx/model.go
- ConversationID
- Button
- SecretStatus
- go_pkg_context
- package.json
- fakeDecisionModel
- Run
- time.Time
- ChatChunk
- New
- app.go
- Backend
- speexdsp/config.go
- ToPlayback
- .disableMic
- fakePlaybackStream
- e2eSink
- NewSegmenter
- go_pkg_time
- Store
- New
- TestAECEndToEndWithRealAdapter
- with
- dto.go
- newSampleQueue
- Resample
- fakeCaptureStream
- VoiceActivityDetector
- NewConversationID
- New
- time.Duration
- planRequestBudget
- SynthesizeRequest
- usage_repository_test.go
- fakeSecretStore
- align_test.go
- newTestDB
- arbiter.go
- load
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
- .Resolve
- ModelProfile
- frameQueue
- eventBuffer
- SettingsService
- chart.tsx
- sentence.go
- collect
- statsFormat.ts
- kinds
- components.json
- context.CancelFunc
- testEnv
- align.go
- fakeEchoCanceller
- ChatRequest
- VoiceConversationCreatedEvent
- ReplyEvent
- updates
- playbackStream
- settings/app/service_test.go
- Message
- TestPhraseQueueBackpressure
- sequenceSink
- build.sh
- EncodeWAVPCM16
- listDevices
- speexdsp_cgo_test.go
- TestVoiceEventSinkEvents
- dependencies
- vars
- tasks
- sync.Mutex
- Pricing
- DecisionModel
- .golangci.yml
- task
- capturePipeline
- newFixture
- rules
- exclusions
- includes
- Summarize
- linters
- fakeVADFactory
- fetch:onnxruntime
- vite-env.d.ts
- conversation-boundaries
- conversation-domain-isolation
- domain-purity
- engines-purity
- platform-purity
- StatsResizeHandle
- shutdown.go
- .Get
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
- testing.T
- fakeArbiter
- DialogueStream
- fakeReplyStream
- MessageBubble.tsx
- DialogueSummary
- DecisionDescriptor
- usageAdapter
- eventRecordingStore
- lockedBuffer
- Record
- domain/usage_test.go
- VoiceReplyDeltaEvent
- DialogueEvent
- usage-boundaries
- voice-boundaries

## God Nodes (most connected - your core abstractions)
1. `Service` - 127 edges
2. `ProfileID` - 123 edges
3. `newTestEnv()` - 120 edges
4. `ConversationID` - 74 edges
5. `Conversation` - 70 edges
6. `MockBackend` - 68 edges
7. `createConversation()` - 62 edges
8. `Settings` - 59 edges
9. `SettingsScreen()` - 59 edges
10. `Profile` - 58 edges

## Surprising Connections (you probably didn't know these)
- `validTranscribeRequest()` --references--> `TranscribeRequest`  [EXTRACTED]
  adapters/stt/openai/openai_test.go → internal/voice/ports/ports.go
- `mustUsageRecord()` --references--> `Record`  [EXTRACTED]
  adapters/persistence/sqlite/usage_repository_test.go → internal/usage/domain/usage.go
- `parseTokenUsage()` --references--> `TokenUsage`  [EXTRACTED]
  adapters/llm/openai/sse.go → internal/conversation/ports/ports.go
- `runCanceller()` --references--> `EchoStats`  [EXTRACTED]
  adapters/aec/speexdsp/fixture_cgo_test.go → internal/voice/ports/echo.go
- `DecisionDescriptor()` --references--> `Descriptor`  [EXTRACTED]
  adapters/decision/decisions/decisions.go → internal/engines/engines.go

## Import Cycles
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/stats_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/service_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/stats_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/stats_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/history_budget_service_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/stats_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/recovery_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/recovery_test.go`
- 2-file cycle: `internal/conversation/app/stats_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/stats_test.go`
- 2-file cycle: `internal/conversation/app/stats_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/stats_test.go`

## Communities (167 total, 16 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.04
Nodes (104): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+96 more)

### Community 1 - "registry_test.go"
Cohesion: 0.09
Nodes (40): floatPtr(), paramSpecs(), paramsFromDomain(), paramSpecs(), floatSpecPtr(), paramSpecs(), TestValidateProfile(), validOmnivoiceProfile() (+32 more)

### Community 2 - "db_test.go"
Cohesion: 0.17
Nodes (20): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+12 more)

### Community 3 - "ConversationID"
Cohesion: 0.06
Nodes (23): memStore, SendMessageCommand, SendUserMessagesCommand, dialogueMemStore, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyStarted, ConversationCreated (+15 more)

### Community 4 - "ProfileID"
Cohesion: 0.14
Nodes (15): fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory, ProfileID, SecretRefFor() (+7 more)

### Community 5 - "conversation/app/service_test.go"
Cohesion: 0.12
Nodes (29): createConversation(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation(), TestListConversations() (+21 more)

### Community 6 - "testEnv"
Cohesion: 0.18
Nodes (17): VoiceState, TestRepeatedCyclesNoGoroutineLeak(), TestCaptureReadErrorTurnsMicOff(), TestPlaybackDeviceFallback(), TestDisableMicStates(), TestReplyFailures(), TestTTSAndPlaybackFailures(), contains() (+9 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.13
Nodes (47): Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler(), TestCloseIdempotent() (+39 more)

### Community 8 - "wailsBackend.ts"
Cohesion: 0.04
Nodes (58): InterruptionDecision, booleanOr(), chatServiceModules, ConversationCreatedPayload, createWailsBackend(), emptyOverallUsage(), firstLoader(), isRecord() (+50 more)

### Community 9 - "Settings"
Cohesion: 0.10
Nodes (29): New(), sampleSettings(), TestStoreSaveCreatesDirectory(), TestStoreSaveOverwrites(), Settings, Store, cleanupMissingReferences(), fakeStore (+21 more)

### Community 10 - ".Get"
Cohesion: 0.14
Nodes (10): New(), newBackend(), TestNonWindowsBackendUnavailable(), newBackend(), TestWindowsKeyringSmoke(), TestWindowsBackendValidatesBeforeWinAPI(), reachableKeyring, unavailableKeyring (+2 more)

### Community 11 - "Profile"
Cohesion: 0.04
Nodes (64): LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), writeFileAtomic(), NewProfileStore() (+56 more)

### Community 12 - "fakeFactory"
Cohesion: 0.36
Nodes (8): Factory, fakeEngine, TestRegistryValidateProfile(), fakeFactory(), llmDescriptor(), TestRegistryBuild(), TestRegistryList(), TestRegistryRegister()

### Community 13 - "VoiceBackend"
Cohesion: 0.07
Nodes (19): fakeAudioDevices, VoiceStatus, unavailableVoiceBackend, clampVolume(), newUnavailableVoiceBackend(), TestUnavailableVoiceBackend(), NewVoiceService(), boolText() (+11 more)

### Community 14 - "MockBackend"
Cohesion: 0.05
Nodes (19): ProfileFormProps, Conversation, EngineProfile, ProfileInput, ProfilesSnapshot, SecretStatus, contextFromMessages(), delay() (+11 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.17
Nodes (9): buildMultipart(), normalizeLanguage(), resolveLanguage(), fakeSTTFactory, fakeTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest (+1 more)

### Community 16 - "go_pkg_fmt"
Cohesion: 0.20
Nodes (22): Params, parseParams(), Clip, wavChunk, wavSpec, clampSample(), decodeFloat32(), decodePCM16() (+14 more)

### Community 17 - "Service"
Cohesion: 0.10
Nodes (9): captureAttempt, ensurePlaybackResult, turnFailure, turnState, Service, drainReplyStream(), errorText(), replyFailureText() (+1 more)

### Community 18 - "backend.ts"
Cohesion: 0.03
Nodes (70): ADR-0006, zustand@^5.1.1, AudioDevice, AudioDevices, ContextOccupancy, ConversationCreatedEvent, ConversationSummary, CostBreakdown (+62 more)

### Community 19 - "newTestEnv"
Cohesion: 0.10
Nodes (35): TestCaptureBufferDropsFramesAndCountsLoss(), TestCaptureResampleAndDownmix(), TestVolumeWhileUnavailableAndStopIdempotent(), TestBargeInFalseDropsFramesDuringSpeaking(), TestBargeInToggleResetsVADAndSegmenter(), TestDefaultArbiterTimeout(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(), TestSinkPanicIsRecovered() (+27 more)

### Community 20 - ".waitFor"
Cohesion: 0.23
Nodes (43): fakeMessage, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply(), TestBargeInTranscriptionFailedKeepsReply() (+35 more)

### Community 21 - "bootstrap/secrets.go"
Cohesion: 0.30
Nodes (3): mapReadError(), TestMapReadError(), credentialW

### Community 22 - "sileroonnx/model.go"
Cohesion: 0.28
Nodes (11): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+3 more)

### Community 23 - "ConversationID"
Cohesion: 0.12
Nodes (25): syncMessages(), upsertConversation(), syncMessageStats(), Conversation, cloneDialogueConversation(), copyConversation(), seedConversation(), buildHistory() (+17 more)

### Community 24 - "Button"
Cohesion: 0.09
Nodes (41): App(), AppSidebar(), NAV_ITEMS, ThemeToggle(), Button(), buttonVariants, Textarea(), ChatScreen() (+33 more)

### Community 25 - "SecretStatus"
Cohesion: 0.06
Nodes (32): fakeEngineCatalog, ProfileInUseError, ProfileUsage, fakeEngineCatalog, profileLookup, registryFactory, Descriptor, EngineType (+24 more)

### Community 26 - "go_pkg_context"
Cohesion: 0.13
Nodes (18): Dependencies, hookDialogue, MicLevelSink, voiceEventEnvelope, voiceDependencies, decodeEventData(), UsageRecorder, playbackSource (+10 more)

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (43): @wailsio/runtime@3.1.0, devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5 (+35 more)

### Community 28 - "fakeDecisionModel"
Cohesion: 0.15
Nodes (14): containsOption(), derefInt(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), validateRequest(), fakeDecisionModel, windowDecisionModel (+6 more)

### Community 30 - "Run"
Cohesion: 0.16
Nodes (14): main(), Config, scalarConfig, registerEvents(), Run(), newSecretStore(), TestRunWithCanceledContextReturnsCleanly(), ConfigFilePath() (+6 more)

### Community 31 - "time.Time"
Cohesion: 0.05
Nodes (71): testClock, BargeInDetected, InterruptionDecided, InterruptionDecision, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted (+63 more)

### Community 32 - "ChatChunk"
Cohesion: 0.06
Nodes (16): mapFinishReason(), parseChunk(), blockingStream, cancelThenEOFStream, ignoreCancelStream, memStream, releaseStream, scriptedStream (+8 more)

### Community 33 - "New"
Cohesion: 0.08
Nodes (58): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), NewSynthesizer(), normalizeLanguage(), normalizeParams(), parseParams() (+50 more)

### Community 34 - "app.go"
Cohesion: 0.43
Nodes (8): contextAwareStream, createConversationResult, TestEventBufferSize(), ContextWindowReporter, TestChatServiceTerminalEventNilStatsOmitted(), conversationRow, messageUpsert, summaryRow

### Community 36 - "speexdsp/config.go"
Cohesion: 0.18
Nodes (22): defaultConfig(), NewFactory(), suppressionFor(), TestFactoryConfigValidation(), TestFactoryDefaults(), TestNewRequestValidation(), TestSuppressionMapping(), WithDenoise() (+14 more)

### Community 37 - "ToPlayback"
Cohesion: 0.16
Nodes (20): PlaybackConverter, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip(), Upmix() (+12 more)

### Community 38 - ".disableMic"
Cohesion: 0.21
Nodes (19): fakeEchoFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious(), constantSamples() (+11 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (16): fakeAudioOutput, fakePlaybackStream, playbackReference, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream() (+8 more)

### Community 40 - "e2eSink"
Cohesion: 0.12
Nodes (7): blockingSink, panicOnceSink, VoiceInterruptionEvent, VoiceReplyFailedEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 41 - "NewSegmenter"
Cohesion: 0.14
Nodes (21): ProcessResult, Segment, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), finite() (+13 more)

### Community 42 - "go_pkg_time"
Cohesion: 0.07
Nodes (47): findAnswer(), hasRejectionPhrase(), mapBadRequestError(), mapStatusError(), rejectsStreamOptions(), rejectsTools(), toMessageDTO(), toToolDTO() (+39 more)

### Community 43 - "Store"
Cohesion: 0.17
Nodes (14): engineSecretResolver, LoadDotEnv(), NewStore(), keyringOrNil(), newTestStore(), TestLoadDotEnv(), TestStoreDelete(), TestStoreKeyringAvailable() (+6 more)

### Community 44 - "New"
Cohesion: 0.11
Nodes (31): Config, Option, TestRequestTimeoutConfiguration(), New(), NewTranscriber(), captureSTTRequest(), TestCloseIdempotent(), TestFactoryRegistryBuild() (+23 more)

### Community 45 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.36
Nodes (5): e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter()

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (39): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+31 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.23
Nodes (14): TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext(), TestSampleQueueWaitEmptyBroadcastsToAllWaiters(), TestSampleQueueWrapsAround(), TestSampleQueueWriteBlocksAndResumes(), TestSampleQueueWriteHonoursContext() (+6 more)

### Community 49 - "Resample"
Cohesion: 0.15
Nodes (20): captureFramer, Resampler, estimateFrequency(), sine(), toneAmplitude(), NewResampler(), Resample(), scaleEstimate() (+12 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.11
Nodes (8): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest

### Community 52 - "NewConversationID"
Cohesion: 0.07
Nodes (36): dialogueAdapter, CostBreakdown, MessageCost, mapDialogueError(), NewConversationID(), NewMessageID(), ParseConversationID(), TestNewIDs() (+28 more)

### Community 53 - "New"
Cohesion: 0.12
Nodes (28): Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest(), fixtureWAV(), TestCloseIdempotent() (+20 more)

### Community 54 - "time.Duration"
Cohesion: 0.10
Nodes (15): config, config, config, reportingModel, serviceOptions, windowedChatModel, config, DecisionModel (+7 more)

### Community 55 - "planRequestBudget"
Cohesion: 0.05
Nodes (58): AppTool, createConversationTool, fakeTool, memTool, overlayRegistry, pendingToolCall, requestBudget, toolCallAccumulator (+50 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.09
Nodes (16): newClipStream(), buildRequestBody(), Config, validateSpeed(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer (+8 more)

### Community 57 - "usage_repository_test.go"
Cohesion: 0.30
Nodes (13): NewUsageRepository(), convIDFromString(), floatPtr(), int64Ptr(), mustUsageRecord(), seedConversation(), splitSQL(), TestUsageRepositoryAppendAndListOrder() (+5 more)

### Community 58 - "fakeSecretStore"
Cohesion: 0.11
Nodes (9): fakeProfileStore, fakeSecretStore, testService, fakeSecretStore, secretStoreAdapter, mapSecretStoreError(), TestSecretStoreAdapter(), SecretSource (+1 more)

### Community 59 - "align_test.go"
Cohesion: 0.34
Nodes (21): defaultAlignConfig(), newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband() (+13 more)

### Community 60 - "newTestDB"
Cohesion: 0.24
Nodes (33): NewConversationRepository(), assertConversationStored(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage() (+25 more)

### Community 61 - "arbiter.go"
Cohesion: 0.18
Nodes (18): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+10 more)

### Community 62 - "load"
Cohesion: 0.22
Nodes (15): staticProvider, load(), TestDefaultDBPath(), TestLoadBrokenJSON(), TestLoadEnvFileOverrides(), TestLoadEnvFileUnknownKeysIgnored(), TestLoadEnvOnly(), TestLoadEnvOverrides() (+7 more)

### Community 63 - "detector_test.go"
Cohesion: 0.09
Nodes (39): NewFactory(), callerFile(), cancelledContext(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), mustReadFile(), newDetector() (+31 more)

### Community 64 - "SpeechUsageEntry"
Cohesion: 0.26
Nodes (7): blockingUsageRecorder, recordingVoiceUsage, decisionOutcome(), DecisionUsageEntry, SpeechUsageEntry, UsageKind, UsageOutcome

### Community 65 - "buildModel"
Cohesion: 0.26
Nodes (25): NewDecisionModel(), buildModel(), testConfig(), TestDecisionModelBadRequestSnippet(), TestDecisionModelBodyTooLarge(), TestDecisionModelCloseIdempotent(), TestDecisionModelContextAlreadyCanceled(), TestDecisionModelContextTimeout() (+17 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.10
Nodes (26): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+18 more)

### Community 67 - "sync.Once"
Cohesion: 0.11
Nodes (15): newSSEStream(), newPCMStream(), blockingChatStream, blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody(), TestIdleTimeoutReaderActiveReadsResetTimer() (+7 more)

### Community 68 - "AudioChunk"
Cohesion: 0.25
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 69 - "ReplyStats"
Cohesion: 0.10
Nodes (28): getConversation(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps(), loadMessageStats(), restoreMessageStats(), statsStepDuration() (+20 more)

### Community 70 - "net/http.Response"
Cohesion: 0.15
Nodes (12): headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit(), ErrorSnippet() (+4 more)

### Community 72 - "Service"
Cohesion: 0.10
Nodes (23): conversationLock, generation, recordedUsageCall, recordingUsageRecorder, roundResult, MessageID, UsageOutcome, effectiveSystemPrompt() (+15 more)

### Community 73 - "replyRun"
Cohesion: 0.17
Nodes (7): controlledDialogueReply, dialogueRequest, fakeConversation, fakeDialogue, replyRun, replyScript, newFakeDialogue()

### Community 74 - "ReferenceRing"
Cohesion: 0.16
Nodes (16): captureEchoStage, ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate() (+8 more)

### Community 75 - "logging_test.go"
Cohesion: 0.10
Nodes (26): capturedLogRecord, captureLogHandler, New(), NewWithFile(), openRotatingWriter(), parseLevel(), captureStderr(), logAllLevels() (+18 more)

### Community 76 - "setupWithOptions"
Cohesion: 0.40
Nodes (14): Option, setupWithOptions(), WithClock(), WithUsageRecorder(), newTestClock(), terminalEvent(), TestSendMessageBudgetFailureHasNoStatsOrEntries(), TestSendMessageCancelledMidStreamRecordsStats() (+6 more)

### Community 77 - "errorMessage"
Cohesion: 0.11
Nodes (8): Settings, UpdateDefaultModelArgs, SettingsServiceModule, hasUpdates(), PendingUpdates, SETTINGS_SAVE_DEBOUNCE_MS, SettingsState, useSettingsStore

### Community 78 - "EventSink"
Cohesion: 0.14
Nodes (9): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction(), TestEventQueueSpoolErrors() (+1 more)

### Community 79 - "EventSink"
Cohesion: 0.24
Nodes (7): newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), EventRecord, EventSpool

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 81 - ".Resolve"
Cohesion: 0.16
Nodes (6): staticSecrets, staticSecrets, failingSecrets, recordingSecrets, SecretResolver, staticSecrets

### Community 82 - "ModelProfile"
Cohesion: 0.22
Nodes (6): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, ProfileProvider

### Community 83 - "frameQueue"
Cohesion: 0.14
Nodes (18): captureDataProc(), captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames() (+10 more)

### Community 84 - "eventBuffer"
Cohesion: 0.26
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "SettingsService"
Cohesion: 0.12
Nodes (12): TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError(), TestSettingsServiceUpdateVoiceSettings(), NewSettingsService() (+4 more)

### Community 86 - "chart.tsx"
Cohesion: 0.25
Nodes (10): ChartContext, ChartContextProps, ChartLegendContent(), ChartStyle(), ChartTooltipContent(), getPayloadConfigFromPayload(), INITIAL_DIMENSION, THEMES (+2 more)

### Community 87 - "sentence.go"
Cohesion: 0.22
Nodes (15): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), firstBoundary(), isClosingRune(), isTerminator(), NewSentenceSplitter() (+7 more)

### Community 88 - "collect"
Cohesion: 0.23
Nodes (19): newFakeStore(), testProfile(), compactProfile(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetDropsTools() (+11 more)

### Community 89 - "statsFormat.ts"
Cohesion: 0.07
Nodes (94): ChartConfig, ChartContainer(), ContextIndicator(), MessageStats(), Row(), Section(), toolValue(), ActivityCard() (+86 more)

### Community 90 - "kinds"
Cohesion: 0.28
Nodes (20): newRequestsRecorder(), scriptedToolCallChunk(), kinds(), TestSendMessageToolDefinitions(), TestSendMessageToolLoopAccumulatesMultipleCalls(), TestSendMessageToolLoopCancelBetweenRounds(), TestSendMessageToolLoopCancelDuringToolExecute(), TestSendMessageToolLoopEmptyFinalText() (+12 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "context.CancelFunc"
Cohesion: 0.11
Nodes (9): enableState, micMonitorMode, micMonitorRun, micMonitorState, openedCapture, microphoneUnavailable(), micLevelSmooth(), TestMicLevelSmooth() (+1 more)

### Community 93 - "testEnv"
Cohesion: 0.15
Nodes (13): testEnv, turnFailureKind, TestPlaybackReferenceNilWithoutAEC(), newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestEventsAfterReplyTerminalAreIgnored(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback() (+5 more)

### Community 94 - "align.go"
Cohesion: 0.20
Nodes (12): absInt(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration(), scratchBuffer(), TestSampleHistoryCopyLast() (+4 more)

### Community 95 - "fakeEchoCanceller"
Cohesion: 0.09
Nodes (8): echoCancellerSnapshot, fakeEchoCanceller, EchoCanceller, EchoOptions, EchoStats, VoiceActivityDetector, Factory, Canceller

### Community 96 - "ChatRequest"
Cohesion: 0.13
Nodes (10): buildRequestBody(), budgetTestModel, fakeChatModel, memModel, plainBudgetModel, requestLog, dialogueChatFactory, dialogueChatModel (+2 more)

### Community 98 - "ReplyEvent"
Cohesion: 0.40
Nodes (3): ReplyEvent, ReplyEventKind, scriptedReplyStream

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - "settings/app/service_test.go"
Cohesion: 0.08
Nodes (49): newUsageAdapter(), newUsageAdapterFixture(), TestUsageAdapterMappingErrorsAndRepoFailure(), TestUsageAdapterRecordUsageMapsPricingAndTool(), TestUsageAdapterSpeechAndDecision(), discardLogger(), newTestSettingsService(), TestRegistryFactoryResolvesProfile() (+41 more)

### Community 102 - "Message"
Cohesion: 0.17
Nodes (11): parseRole(), parseStatus(), restoreMessage(), Message, MessageStatus, Role, RestoreMessage(), validateActiveGeneration() (+3 more)

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.13
Nodes (21): voiceCloser, newVoiceBackend(), TestNewVoiceBackendFallsBackWithoutONNXRuntime(), TestNewVoiceBackendWithoutCgo(), containsFloat(), itoa(), newCountingDialogueStream(), TestInitialVolumeAndLiveSetVolume() (+13 more)

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "EncodeWAVPCM16"
Cohesion: 0.17
Nodes (16): Frame, Framer, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush(), TestFramerReset(), TestFramerWrite(), testSignal() (+8 more)

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 108 - "speexdsp_cgo_test.go"
Cohesion: 0.32
Nodes (14): benchmarkSignal(), erleDB(), rms(), rmsDB(), runCanceller(), echoOptions(), TestCalibrationStall(), TestCancellerEchoSuppression() (+6 more)

### Community 109 - "TestVoiceEventSinkEvents"
Cohesion: 0.33
Nodes (6): VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 110 - "dependencies"
Cohesion: 0.14
Nodes (12): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, recharts@^3.11.3 (+4 more)

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "sync.Mutex"
Cohesion: 0.15
Nodes (4): trackingReplyStream, transcriptScript, e2eSTTFactory, e2eTranscriber

### Community 114 - "Pricing"
Cohesion: 0.28
Nodes (7): Pricing, cloneFloat(), ParsePricing(), ptr(), TestParsePricing(), TestPricingIsEmptyAndClone(), validatePricing()

### Community 115 - "DecisionModel"
Cohesion: 0.22
Nodes (10): contextWindow(), New(), TestNewValidation(), withContextError(), WithDecisionTimeout(), WithLogger(), Arbiter, Option (+2 more)

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 118 - "capturePipeline"
Cohesion: 0.21
Nodes (5): capturePipeline, sttResult, segmentLevel(), TestSegmentLevel(), micLevelFromSamples()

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

### Community 133 - "StatsResizeHandle"
Cohesion: 0.38
Nodes (4): StatsResizeHandle(), handleLostPointerCapture(), restoreBody(), stopDrag()

### Community 134 - "shutdown.go"
Cohesion: 0.20
Nodes (4): appEmitter, shutdownWatcher, TestWatchContext(), watchContext()

### Community 135 - ".Get"
Cohesion: 0.29
Nodes (7): targetName(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef(), validateValue(), windowsKeyring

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
Cohesion: 0.13
Nodes (6): countingSink, gatedSink, VoiceReplyDoneEvent, newGatedSink(), TestEventQueueConcurrentEnqueueDrain(), TestRunEventsFinalDrainIncludesSpill()

### Community 144 - "audio-purity"
Cohesion: 0.67
Nodes (3): deny, files, audio-purity

### Community 145 - "settings-app-boundaries"
Cohesion: 0.67
Nodes (3): settings-app-boundaries, deny, files

### Community 146 - "context.Context"
Cohesion: 0.05
Nodes (21): DefaultModelPatch, fakePreferences, GenerationParamsPatch, e2ePrefs, settingsAudioProfiles, newVoiceBackend(), noopVoiceCloser(), readPlaybackVolume() (+13 more)

### Community 147 - "usage/app/service.go"
Cohesion: 0.33
Nodes (8): Option, Service, NewService(), floatPtr(), TestServiceRecord(), TestServiceSummaries(), WithClock(), UsageRepository

### Community 148 - "testing.T"
Cohesion: 0.05
Nodes (63): TestDefaultPrompts(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles(), TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(), TestProfileStoreRoundTrip() (+55 more)

### Community 149 - "fakeArbiter"
Cohesion: 0.47
Nodes (3): fakeArbiter, ArbiterInput, ArbiterResult

### Community 150 - "DialogueStream"
Cohesion: 0.24
Nodes (3): e2eDialogue, formatConversationContext(), DialogueMessage

### Community 152 - "MessageBubble.tsx"
Cohesion: 0.46
Nodes (6): MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 154 - "DecisionDescriptor"
Cohesion: 0.29
Nodes (7): DecisionDescriptor(), floatPtr(), ValidateDecisionProfile(), TestDecisionDescriptor(), testProfile(), TestValidateDecisionProfile(), newDecisionRegistry()

### Community 155 - "usageAdapter"
Cohesion: 0.17
Nodes (11): usageAdapter, Kind, Outcome, UsageKind, clonePricing(), usageKindFromConversation(), usageOutcomeFromConversation(), usageOutcomeFromVoice() (+3 more)

### Community 156 - "eventRecordingStore"
Cohesion: 0.40
Nodes (3): eventRecordingStore, AssistantReplyFailed, resetFailedEvents()

### Community 158 - "Record"
Cohesion: 0.22
Nodes (8): fromUsageRecordRow(), toUsageInsertRow(), fakeRepo, recordingUsageRepo, Record, ValidateRecord(), usageInsertRow, usageRecordRow

### Community 160 - "domain/usage_test.go"
Cohesion: 0.34
Nodes (13): estimateCost(), NewRecord(), roundedMicros(), baseRecord(), floatPtr(), int64Ptr(), TestMessageCosts(), TestMessageCostsRoundingKeepsComponentsSummingToTotal() (+5 more)

### Community 164 - "DialogueEvent"
Cohesion: 0.12
Nodes (10): controlledReplyStream, countingDialogueStream, replyOrErr, sequenceReplyStream, dialogueStream, e2eDialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind() (+2 more)

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 519 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **16 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `ProfileID`, `Profile`, `VoiceBackend`, `go_pkg_fmt`, `go_pkg_context`, `time.Time`, `fakePlaybackStream`, `Resample`, `time.Duration`, `arbiter.go`, `sync.Once`, `ReferenceRing`, `frameQueue`, `eventBuffer`, `context.CancelFunc`, `TestPhraseQueueBackpressure`, `sync.Mutex`, `capturePipeline`, `gatedSink`, `context.Context`?**
  _High betweenness centrality (0.022) - this node is a cross-community bridge._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.03817016317016317 - nodes in this community are weakly interconnected._
- **Why does `eventBuffer` connect `eventBuffer` to `Service`, `go_pkg_context`, `time.Duration`, `EventSink`, `context.CancelFunc`, `sync.Mutex`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `registry_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.09235209235209235 - nodes in this community are weakly interconnected._
- **Why does `ConversationID` connect `ConversationID` to `registry_test.go`, `conversation/app/service_test.go`, `ConversationID`, `NewConversationID`, `usage_repository_test.go`, `newTestDB`, `ReplyStats`, `Service`, `ReplyEvent`, `settings/app/service_test.go`, `usageAdapter`, `eventRecordingStore`?**
  _High betweenness centrality (0.011) - this node is a cross-community bridge._
- **Should `ConversationID` be split into smaller, more focused modules?**
  _Cohesion score 0.06359189378057302 - nodes in this community are weakly interconnected._