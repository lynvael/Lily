# Graph Report - Lily  (2026-12-24)

## Corpus Check
- 312 files · ~370,128 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 4689 nodes · 19181 edges · 161 communities (142 shown, 19 thin omitted)
- Extraction: 79% EXTRACTED · 21% INFERRED · 0% AMBIGUOUS · INFERRED: 4046 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `8f04dbbd`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- encoding/json.RawMessage
- turnState
- ConversationID
- ProfileID
- conversation/app/service_test.go
- testEnv
- llm/openai/openai_test.go
- wailsBackend.ts
- Settings
- context.Context
- Profile
- EngineType
- VoiceBackend
- MockBackend
- fakeSTTFactory
- adapter_test.go
- Service
- backend.ts
- newTestEnv
- .waitFor
- Service
- sileroonnx/model.go
- ConversationID
- captureLogHandler
- NewProfilesService
- go_pkg_context
- package.json
- fakeDecisionModel
- parseUIDTO
- Run
- time.Time
- ChatChunk
- New
- newVoiceBackend
- Backend
- speexdsp/config.go
- Resample
- .disableMic
- fakePlaybackStream
- blockingSink
- NewSegmenter
- NewClient
- fakeDialogue
- New
- TestAECEndToEndWithRealAdapter
- with
- dto.go
- newSampleQueue
- fakePreferences
- fakeCaptureStream
- VoiceActivityDetector
- NewConversationID
- New
- time.Duration
- planRequestBudget
- SynthesizeRequest
- setupWindowed
- toEngineCapabilitiesDTO
- align_test.go
- newTestDB
- VoiceReplyCancelledEvent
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
- AudioDevices
- ModelProfile
- frameQueue
- eventBuffer
- NewSettingsService
- chart.tsx
- sentence.go
- NewService
- statsFormat.ts
- kinds
- components.json
- context.CancelFunc
- testEnv
- align.go
- fakeEchoCanceller
- NewEngineProfile
- VoiceServiceModule
- ReplyEvent
- updates
- playbackStream
- settings/app/service_test.go
- buildRequestBody
- TestPhraseQueueBackpressure
- sequenceSink
- build.sh
- capturePipeline
- listDevices
- speexdsp_cgo_test.go
- e2eSink
- resolveLibraryPath
- vars
- tasks
- sync.Mutex
- Pricing
- .decideStage
- .golangci.yml
- task
- rotatingWriter
- newFixture
- rules
- exclusions
- includes
- Summarize
- linters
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
- fakeSettingsBackend
- newUsageAdapterFixture
- monitor_test.go
- fakeArbiter
- fakeReplyStream
- DialogueSummary
- .RecordUsage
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
- `newVoiceBackend()` --calls--> `WithLogger()`  [EXTRACTED]
  internal/bootstrap/voice_cgo.go → adapters/arbiter/decision/arbiter.go
- `newVoiceBackend()` --calls--> `New()`  [EXTRACTED]
  internal/bootstrap/voice_cgo.go → adapters/arbiter/decision/arbiter.go
- `contextWindow()` --references--> `DecisionModel`  [EXTRACTED]
  adapters/arbiter/decision/arbiter.go → internal/voice/ports/ports.go
- `DecisionDescriptor()` --calls--> `TokenPriceSpecs()`  [EXTRACTED]
  adapters/decision/decisions/decisions.go → internal/engines/pricing.go
- `ValidateDecisionProfile()` --references--> `Profile`  [EXTRACTED]
  adapters/decision/decisions/decisions.go → internal/engines/engines.go

## Import Cycles
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `adapters/arbiter/decision/arbiter_test.go -> adapters/arbiter/decision/context_window_test.go -> adapters/arbiter/decision/arbiter_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/idle_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/idle_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/idle_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/ids_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/ids_test.go`
- 2-file cycle: `internal/conversation/domain/ids_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/ids_test.go`
- 2-file cycle: `internal/conversation/domain/params_test.go -> internal/conversation/domain/stats_test.go -> internal/conversation/domain/params_test.go`
- 2-file cycle: `adapters/llm/openai/openai_test.go -> adapters/llm/openai/profile_test.go -> adapters/llm/openai/openai_test.go`
- 2-file cycle: `adapters/llm/openai/openai_test.go -> adapters/llm/openai/stats_test.go -> adapters/llm/openai/openai_test.go`
- 2-file cycle: `adapters/llm/openai/profile_test.go -> adapters/llm/openai/stats_test.go -> adapters/llm/openai/profile_test.go`
- 2-file cycle: `adapters/stt/openai/openai_test.go -> adapters/stt/openai/profile_test.go -> adapters/stt/openai/openai_test.go`
- 2-file cycle: `adapters/tts/omnivoice/omnivoice_test.go -> adapters/tts/omnivoice/profile_test.go -> adapters/tts/omnivoice/omnivoice_test.go`
- 2-file cycle: `adapters/tts/openai/openai_test.go -> adapters/tts/openai/profile_test.go -> adapters/tts/openai/openai_test.go`
- 2-file cycle: `adapters/settings/file/profiles_test.go -> adapters/settings/file/store_test.go -> adapters/settings/file/profiles_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/fakes_test.go`

## Communities (161 total, 19 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.03
Nodes (110): App(), AppSidebar(), NAV_ITEMS, root, rootElement, ThemeToggle(), Button(), buttonVariants (+102 more)

### Community 1 - "encoding/json.RawMessage"
Cohesion: 0.07
Nodes (39): floatPtr(), paramSpecs(), parseContextWindow(), parseStreamError(), scalarString(), Params, parseParams(), paramSpecs() (+31 more)

### Community 2 - "turnState"
Cohesion: 0.20
Nodes (6): turnFailure, turnState, drainReplyStream(), errorText(), replyFailureText(), DialogueStream

### Community 3 - "ConversationID"
Cohesion: 0.08
Nodes (23): convIDFromString(), eventRecordingStore, memStore, SendUserMessagesCommand, dialogueMemStore, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyFailed (+15 more)

### Community 4 - "ProfileID"
Cohesion: 0.16
Nodes (12): fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory, ProfileID, newFakeProfiles() (+4 more)

### Community 5 - "conversation/app/service_test.go"
Cohesion: 0.18
Nodes (20): createConversation(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation(), TestListConversations() (+12 more)

### Community 6 - "testEnv"
Cohesion: 0.14
Nodes (16): testEnv, VoiceState, TestCaptureBufferDropsFramesAndCountsLoss(), TestInitialVolumeAndLiveSetVolume(), TestRepeatedCyclesNoGoroutineLeak(), TestCaptureReadErrorTurnsMicOff(), TestPlaybackDeviceFallback(), TestDisableMicStates() (+8 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.06
Nodes (62): buildRequestBody(), Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler() (+54 more)

### Community 8 - "wailsBackend.ts"
Cohesion: 0.04
Nodes (62): CostBreakdown, EngineCapabilities, InterruptionDecision, ReplyStepStats, ToolCallStats, booleanOr(), chatServiceModules, ConversationCreatedPayload (+54 more)

### Community 9 - "Settings"
Cohesion: 0.12
Nodes (31): New(), sampleSettings(), TestStoreSaveCreatesDirectory(), TestStoreSaveOverwrites(), Settings, SettingsUpdated, Store, cleanupMissingReferences() (+23 more)

### Community 10 - "context.Context"
Cohesion: 0.03
Nodes (47): New(), newBackend(), TestNonWindowsBackendUnavailable(), newBackend(), TestWindowsKeyringSmoke(), TestWindowsBackendValidatesBeforeWinAPI(), staticSecrets, staticSecrets (+39 more)

### Community 11 - "Profile"
Cohesion: 0.06
Nodes (43): TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), writeFileAtomic(), NewProfileStore(), sampleCatalog(), testProfileStore(), TestProfileStoreLoadInvalidFiles() (+35 more)

### Community 12 - "EngineType"
Cohesion: 0.05
Nodes (45): DecisionDescriptor(), floatPtr(), ValidateDecisionProfile(), TestDecisionDescriptor(), LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), STTDescriptor() (+37 more)

### Community 13 - "VoiceBackend"
Cohesion: 0.08
Nodes (15): VoiceStatus, unavailableVoiceBackend, TestUnavailableVoiceBackend(), NewVoiceService(), boolText(), floatText(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic() (+7 more)

### Community 14 - "MockBackend"
Cohesion: 0.03
Nodes (67): ADR-0006, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedEvent, ConversationSummary, CostSummary, DialogueUsage (+59 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.15
Nodes (8): fakeSTTFactory, fakeTranscriber, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest, Transcript

### Community 16 - "adapter_test.go"
Cohesion: 0.17
Nodes (16): captureFrameCapacity(), captureFrameSlots(), decodePlaybackF32(), newTestCaptureStream(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames(), TestCaptureStreamFramePoolIsBoundedAndRecycles(), TestCaptureStreamQueueCapacityIsEight() (+8 more)

### Community 17 - "Service"
Cohesion: 0.12
Nodes (4): captureAttempt, ensurePlaybackResult, sttResult, Service

### Community 18 - "backend.ts"
Cohesion: 0.06
Nodes (64): Input(), Label(), Switch(), MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags() (+56 more)

### Community 19 - "newTestEnv"
Cohesion: 0.08
Nodes (57): TestDefaultPrompts(), testStore(), TestStoreLoadExplicitNoiseSuppressionFalseZeroKept(), TestStoreLoadInvalidJSON(), TestStoreLoadInvalidSettings(), TestStoreLoadInvalidVoiceFields(), TestStoreLoadLegacyFileDefaults(), TestStoreLoadLegacyFileZeroParamsMaterializesDefaults() (+49 more)

### Community 20 - ".waitFor"
Cohesion: 0.22
Nodes (46): fakeMessage, transcriptScript, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply() (+38 more)

### Community 21 - "Service"
Cohesion: 0.21
Nodes (4): TestSettingsSelectArbiterProfileWithEngineCatalog(), Service, TestServiceProfileValidationForSettings(), TestServiceSelectAudioProfiles()

### Community 22 - "sileroonnx/model.go"
Cohesion: 0.16
Nodes (17): callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestModelFileChecksum(), TestResolveModelPath() (+9 more)

### Community 23 - "ConversationID"
Cohesion: 0.10
Nodes (30): parseStatus(), syncMessages(), assertConversationStored(), assertTimeMillis(), upsertConversation(), syncMessageStats(), Conversation, Message (+22 more)

### Community 24 - "captureLogHandler"
Cohesion: 0.18
Nodes (3): capturedLogRecord, captureLogHandler, fanoutHandler

### Community 25 - "NewProfilesService"
Cohesion: 0.12
Nodes (22): SecretRefFor(), TestProfileJSONIgnoresLegacySecretRef(), TestSecretRefDerivation(), decodeProfileParams(), degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr() (+14 more)

### Community 26 - "go_pkg_context"
Cohesion: 0.05
Nodes (93): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+85 more)

### Community 27 - "package.json"
Cohesion: 0.05
Nodes (55): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, recharts@^3.11.3 (+47 more)

### Community 28 - "fakeDecisionModel"
Cohesion: 0.18
Nodes (13): containsOption(), derefInt(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), validateRequest(), fakeDecisionModel, decisionUsageDTO (+5 more)

### Community 29 - "parseUIDTO"
Cohesion: 0.17
Nodes (13): decodeVoiceEvent(), encodeVoiceEvent(), voiceEventKind(), collectJSONStructFields(), collectStringConsts(), jsonFieldsOf(), parseUIDTO(), removeString() (+5 more)

### Community 30 - "Run"
Cohesion: 0.13
Nodes (15): main(), Config, scalarConfig, staticProvider, registerEvents(), Run(), newSecretStore(), TestRunWithCanceledContextReturnsCleanly() (+7 more)

### Community 31 - "time.Time"
Cohesion: 0.05
Nodes (70): BargeInDetected, InterruptionDecided, InterruptionDecision, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed (+62 more)

### Community 32 - "ChatChunk"
Cohesion: 0.06
Nodes (17): mapFinishReason(), parseChunk(), blockingChatStream, blockingStream, cancelThenEOFStream, ignoreCancelStream, memStream, releaseStream (+9 more)

### Community 33 - "New"
Cohesion: 0.13
Nodes (48): acceptForFormat(), TestTimeoutConfiguration(), New(), assertFixtureClip(), captureTTSRequest(), encodePCMSamples(), fixturePCM(), fixtureWAV() (+40 more)

### Community 34 - "newVoiceBackend"
Cohesion: 0.22
Nodes (12): TestEnvironmentCloseIsIdempotent(), TestMain(), CloseEnvironment(), Initialize(), voiceCloser, newVoiceBackend(), TestNewVoiceBackendFallsBackWithoutONNXRuntime(), clampVolume() (+4 more)

### Community 36 - "speexdsp/config.go"
Cohesion: 0.19
Nodes (20): defaultConfig(), NewFactory(), TestFactoryConfigValidation(), TestFactoryDefaults(), TestNewRequestValidation(), WithDenoise(), WithEchoSuppress(), WithFilterMs() (+12 more)

### Community 37 - "Resample"
Cohesion: 0.07
Nodes (45): PlaybackConverter, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip(), Upmix() (+37 more)

### Community 38 - ".disableMic"
Cohesion: 0.16
Nodes (21): fakeEchoFactory, fakeVADFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious() (+13 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (16): fakeAudioOutput, fakePlaybackStream, playbackReference, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream() (+8 more)

### Community 40 - "blockingSink"
Cohesion: 0.17
Nodes (3): blockingSink, panicOnceSink, VoiceReplyDoneEvent

### Community 41 - "NewSegmenter"
Cohesion: 0.15
Nodes (20): ProcessResult, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), finite(), NewSegmenter() (+12 more)

### Community 42 - "NewClient"
Cohesion: 0.40
Nodes (4): NewClient(), NewTransport(), TestNewClient(), TestNewTransport()

### Community 43 - "fakeDialogue"
Cohesion: 0.20
Nodes (6): dialogueRequest, fakeConversation, fakeDialogue, replyScript, newFakeDialogue(), newFakeReplyStream()

### Community 44 - "New"
Cohesion: 0.15
Nodes (29): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), normalizeLanguage(), resolveLanguage(), captureSTTRequest() (+21 more)

### Community 45 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.15
Nodes (8): fakeAudioInput, e2eAudioInput, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter(), CaptureRequest

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (39): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+31 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.23
Nodes (14): TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext(), TestSampleQueueWaitEmptyBroadcastsToAllWaiters(), TestSampleQueueWrapsAround(), TestSampleQueueWriteBlocksAndResumes(), TestSampleQueueWriteHonoursContext() (+6 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.16
Nodes (6): fakeCaptureStream, e2eCaptureStream, newFakeCaptureStream(), captureStream, AudioFrame, CaptureInfo

### Community 51 - "VoiceActivityDetector"
Cohesion: 0.16
Nodes (5): fakeVAD, e2eVAD, EchoCanceller, EchoOptions, VoiceActivityDetector

### Community 52 - "NewConversationID"
Cohesion: 0.08
Nodes (30): SendMessageCommand, dialogueAdapter, mapDialogueError(), NewConversationID(), NewMessageID(), ParseConversationID(), TestNewIDs(), errorText() (+22 more)

### Community 53 - "New"
Cohesion: 0.13
Nodes (28): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), assertFixtureClip(), captureTTSRequest(), fixtureWAV() (+20 more)

### Community 54 - "time.Duration"
Cohesion: 0.11
Nodes (27): NewDecisionModel(), config, statsStepDuration(), config, NewTranscriber(), WithLogger(), NewSynthesizer(), WithLogger() (+19 more)

### Community 55 - "planRequestBudget"
Cohesion: 0.05
Nodes (58): AppTool, createConversationTool, fakeTool, lockedBuffer, memTool, overlayRegistry, pendingToolCall, requestBudget (+50 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.11
Nodes (10): newClipStream(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, newFakeTTSFactory(), clipStream, AudioClip (+2 more)

### Community 57 - "setupWindowed"
Cohesion: 0.36
Nodes (8): compactProfile(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetFailsBeforeStream(), TestSendMessageContextBudgetSystemPromptTooLarge(), TestSendMessageContextBudgetToolLoopTransientTail(), TestSendUserMessagesBatchKeptAsNewestUnit()

### Community 58 - "toEngineCapabilitiesDTO"
Cohesion: 0.20
Nodes (7): Capabilities, copyFloatPtr(), copyInts(), copyStrings(), toEngineCapabilitiesDTO(), toEngineDescriptorDTO(), toParamSpecDTO()

### Community 59 - "align_test.go"
Cohesion: 0.37
Nodes (19): newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband(), TestAlignerIgnoresUncorrelatedInput() (+11 more)

### Community 60 - "newTestDB"
Cohesion: 0.12
Nodes (58): NewConversationRepository(), convID(), execSQL(), msgID(), mustConversation(), mustMessage(), streamingFixture(), TestConversationRepositoryConcurrentAccess() (+50 more)

### Community 62 - "load"
Cohesion: 0.29
Nodes (14): load(), TestDefaultDBPath(), TestLoadBrokenJSON(), TestLoadEnvFileOverrides(), TestLoadEnvFileUnknownKeysIgnored(), TestLoadEnvOnly(), TestLoadEnvOverrides(), TestLoadJSONBeatenByEnvFile() (+6 more)

### Community 63 - "detector_test.go"
Cohesion: 0.15
Nodes (22): NewFactory(), cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames() (+14 more)

### Community 64 - "SpeechUsageEntry"
Cohesion: 0.23
Nodes (8): blockingUsageRecorder, recordingVoiceUsage, usageOutcomeFromVoice(), decisionOutcome(), DecisionUsageEntry, SpeechUsageEntry, UsageKind, UsageOutcome

### Community 65 - "buildModel"
Cohesion: 0.23
Nodes (26): buildModel(), testConfig(), TestDecisionModelBadRequestSnippet(), TestDecisionModelBodyTooLarge(), TestDecisionModelCloseIdempotent(), TestDecisionModelContextAlreadyCanceled(), TestDecisionModelContextTimeout(), TestDecisionModelContextWindow() (+18 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.13
Nodes (14): newSSEStream(), newPCMStream(), blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody(), TestIdleTimeoutReaderActiveReadsResetTimer(), TestIdleTimeoutReaderCloseStopsTimerAndUnblocksRead() (+6 more)

### Community 68 - "AudioChunk"
Cohesion: 0.29
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 69 - "ReplyStats"
Cohesion: 0.09
Nodes (33): getConversation(), parseRole(), restoreMessage(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps(), loadMessageStats() (+25 more)

### Community 70 - "net/http.Response"
Cohesion: 0.12
Nodes (16): headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit(), ErrorSnippet() (+8 more)

### Community 72 - "Service"
Cohesion: 0.10
Nodes (20): conversationLock, generation, recordedUsageCall, recordingUsageRecorder, MessageID, UsageOutcome, effectiveSystemPrompt(), ReplyStream (+12 more)

### Community 74 - "ReferenceRing"
Cohesion: 0.21
Nodes (15): ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate(), TestReferenceReaderUnderrunIsSilence() (+7 more)

### Community 75 - "logging_test.go"
Cohesion: 0.22
Nodes (20): New(), NewWithFile(), parseLevel(), captureStderr(), logAllLevels(), readLogFile(), TestNew(), TestNewStderrLevels() (+12 more)

### Community 76 - "setupWithOptions"
Cohesion: 0.37
Nodes (15): testClock, Option, setupWithOptions(), WithClock(), WithUsageRecorder(), newTestClock(), terminalEvent(), TestSendMessageBudgetFailureHasNoStatsOrEntries() (+7 more)

### Community 78 - "EventSink"
Cohesion: 0.14
Nodes (9): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction() (+1 more)

### Community 79 - "EventSink"
Cohesion: 0.25
Nodes (11): NewEventSpool(), newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), TestEventSpoolPersistsAcrossReopen(), TestEventSpoolSchemaConstraints() (+3 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 82 - "ModelProfile"
Cohesion: 0.22
Nodes (6): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, ProfileProvider

### Community 83 - "frameQueue"
Cohesion: 0.22
Nodes (8): captureDataProc(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestFrameQueueDropsOnOverflow(), newFrameQueue(), captureSource, frameQueue, playbackSource

### Community 84 - "eventBuffer"
Cohesion: 0.19
Nodes (5): eventBuffer, isPriorityEvent(), TestIsPriorityEvent(), EventRecord, EventSpool

### Community 85 - "NewSettingsService"
Cohesion: 0.15
Nodes (13): ptr(), TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError(), TestSettingsServiceUpdateDefaultModelMapsParamsToPatch(), TestUpdateDefaultModelArgsJSONContract() (+5 more)

### Community 86 - "chart.tsx"
Cohesion: 0.29
Nodes (9): ChartContext, ChartContextProps, ChartLegendContent(), ChartTooltipContent(), getPayloadConfigFromPayload(), INITIAL_DIMENSION, THEMES, TooltipNameType (+1 more)

### Community 87 - "sentence.go"
Cohesion: 0.09
Nodes (31): SentenceSplitter, SentenceSplitterConfig, Clip, wavChunk, wavSpec, clampSample(), decodeFloat32(), decodePCM16() (+23 more)

### Community 88 - "NewService"
Cohesion: 0.28
Nodes (9): newFakeStore(), testProfile(), TestRecoverInterruptedGenerations(), TestRecoverInterruptedGenerationsErrors(), NewService(), TestSendMessageDirective(), TestSendMessageErrors(), newMemStore() (+1 more)

### Community 89 - "statsFormat.ts"
Cohesion: 0.07
Nodes (95): ChartConfig, ChartContainer(), ChartStyle(), ContextIndicator(), MessageStats(), Row(), Section(), toolValue() (+87 more)

### Community 90 - "kinds"
Cohesion: 0.23
Nodes (27): newRequestsRecorder(), scriptedToolCallChunk(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsTools(), collect(), kinds(), TestSendMessageStreamOpenFailure(), TestSendMessageToolDefinitions() (+19 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "context.CancelFunc"
Cohesion: 0.11
Nodes (8): enableState, micMonitorMode, micMonitorRun, micMonitorState, openedCapture, microphoneUnavailable(), micLevelSmooth(), CaptureStream

### Community 93 - "testEnv"
Cohesion: 0.22
Nodes (9): turnFailureKind, newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(), TestReplyEventsBargeInYieldCancelledThenNewTurn(), TestReplyEventsDeferredFailureDuringBargeIn(), TestReplyEventsEmptyAndFailed() (+1 more)

### Community 94 - "align.go"
Cohesion: 0.18
Nodes (14): absInt(), defaultAlignConfig(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration(), scratchBuffer() (+6 more)

### Community 95 - "fakeEchoCanceller"
Cohesion: 0.10
Nodes (8): suppressionFor(), TestSuppressionMapping(), echoCancellerSnapshot, fakeEchoCanceller, EchoStats, NoiseSuppression, Canceller, suppressionSettings

### Community 96 - "NewEngineProfile"
Cohesion: 0.36
Nodes (9): EngineProfile, NewEngineProfile(), normalizeEngineProfile(), normalizeProfileParams(), TestNewEngineProfile(), TestProfileIDValidation(), TestValidateEngineProfile(), validEngineProfile() (+1 more)

### Community 98 - "ReplyEvent"
Cohesion: 0.15
Nodes (12): ReplyEvent, ReplyEventKind, dialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind(), sendAndCollectAsync(), TestReplyStreamCancelWhileEmitBlocked(), TestReplyStreamCloseDropsNonTerminalWhenFull() (+4 more)

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - "settings/app/service_test.go"
Cohesion: 0.07
Nodes (46): fakeSecretStore, testService, discardLogger(), newTestSettingsService(), TestRegistryFactoryResolvesProfile(), Option, New(), baseProfiles() (+38 more)

### Community 102 - "buildRequestBody"
Cohesion: 0.29
Nodes (8): buildRequestBody(), normalizeLanguage(), normalizeParams(), parseParams(), resolveFormat(), responseFormatOrDefault(), validateSpeed(), Params

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.24
Nodes (13): itoa(), newCountingDialogueStream(), TestPhraseQueueBackpressure(), Option, TestNewServiceValidation(), WithArbiterTimeout(), WithCaptureBufferCapacity(), WithClock() (+5 more)

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "capturePipeline"
Cohesion: 0.13
Nodes (16): captureEchoStage, captureFramer, capturePipeline, Frame, Framer, Resampler, NewFramer(), TestFramerAppendsToDestination() (+8 more)

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 108 - "speexdsp_cgo_test.go"
Cohesion: 0.33
Nodes (13): benchmarkSignal(), erleDB(), rms(), rmsDB(), runCanceller(), echoOptions(), TestCalibrationStall(), TestCancellerEchoSuppression() (+5 more)

### Community 109 - "e2eSink"
Cohesion: 0.13
Nodes (11): VoiceConversationCreatedEvent, VoiceInterruptionEvent, VoiceMicLevelEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink, NewVoiceEventSink(), TestVoiceEventSinkEvents() (+3 more)

### Community 110 - "resolveLibraryPath"
Cohesion: 0.39
Nodes (8): setExecutablePath(), TestResolveRuntimeLibraryErrors(), TestResolveRuntimeLibraryFromExecutableDirectory(), TestResolveRuntimeLibraryIgnoresWorkingDirectory(), TestResolveRuntimeLibraryUsesArgumentAndEnvironment(), defaultLibraryName(), existingFile(), resolveLibraryPath()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "sync.Mutex"
Cohesion: 0.24
Nodes (4): trackingReplyStream, fakeEmitter, panicOnceEmitter, recordedEvent

### Community 114 - "Pricing"
Cohesion: 0.28
Nodes (7): Pricing, cloneFloat(), ParsePricing(), ptr(), TestParsePricing(), TestPricingIsEmptyAndClone(), validatePricing()

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 119 - "newFixture"
Cohesion: 0.15
Nodes (30): New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors() (+22 more)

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
Cohesion: 0.23
Nodes (9): mapReadError(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef(), validateValue() (+1 more)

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

### Community 146 - "fakeSettingsBackend"
Cohesion: 0.07
Nodes (7): DefaultModelPatch, GenerationParamsPatch, TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateVoiceSettings(), fakeSettingsBackend, SettingsBackend, SettingsService

### Community 147 - "newUsageAdapterFixture"
Cohesion: 0.15
Nodes (17): usageAdapter, Kind, newUsageAdapter(), newUsageAdapterFixture(), TestUsageAdapterMappingErrorsAndRepoFailure(), TestUsageAdapterRecordUsageMapsPricingAndTool(), TestUsageAdapterSpeechAndDecision(), Option (+9 more)

### Community 148 - "monitor_test.go"
Cohesion: 0.21
Nodes (18): TestNewServiceRejectsNonPositiveMicLevelInterval(), monitorSamples(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelFromSamples(), TestMicLevelsBypassEventBufferAndSpool(), TestMicLevelSmooth(), TestMicMonitorEnableDisableTransitions() (+10 more)

### Community 149 - "fakeArbiter"
Cohesion: 0.26
Nodes (7): fakeArbiter, sequenceDecisions(), ArbiterConfig, ArbiterDecision, ArbiterInput, ArbiterResult, InterruptionArbiter

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 155 - ".RecordUsage"
Cohesion: 0.24
Nodes (5): Outcome, UsageKind, clonePricing(), usageKindFromConversation(), usageOutcomeFromConversation()

### Community 158 - "Record"
Cohesion: 0.13
Nodes (15): fromUsageRecordRow(), toUsageInsertRow(), fakeRepo, recordingUsageRepo, CostBreakdown, MessageCost, Record, allocateCostBreakdown() (+7 more)

### Community 160 - "domain/usage_test.go"
Cohesion: 0.27
Nodes (13): estimateCost(), NewRecord(), roundedMicros(), baseRecord(), floatPtr(), int64Ptr(), TestMessageCosts(), TestMessageCostsRoundingKeepsComponentsSummingToTotal() (+5 more)

### Community 164 - "DialogueEvent"
Cohesion: 0.17
Nodes (6): controlledReplyStream, countingDialogueStream, replyOrErr, sequenceReplyStream, e2eDialogueStream, DialogueEvent

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

## Knowledge Gaps
- **3 isolated node(s):** `ADR-0006`, `CGO_ENABLED`, `github.com/lynvael/Lily`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 521 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **19 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `turnState`, `ProfileID`, `context.Context`, `EngineType`, `VoiceBackend`, `go_pkg_context`, `time.Time`, `fakePlaybackStream`, `time.Duration`, `SynthesizeRequest`, `ReferenceRing`, `AudioDevices`, `frameQueue`, `eventBuffer`, `context.CancelFunc`, `capturePipeline`, `sync.Mutex`, `gatedSink`, `fakeArbiter`?**
  _High betweenness centrality (0.026) - this node is a cross-community bridge._
- **What connects `ADR-0006`, `CGO_ENABLED`, `github.com/lynvael/Lily` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.03451676528599606 - nodes in this community are weakly interconnected._
- **Why does `fakePreferences` connect `fakePreferences` to `testEnv`, `context.Context`, `go_pkg_context`, `fakeEchoCanceller`, `sync.Mutex`, `fakeArbiter`?**
  _High betweenness centrality (0.019) - this node is a cross-community bridge._
- **Should `encoding/json.RawMessage` be split into smaller, more focused modules?**
  _Cohesion score 0.06968641114982578 - nodes in this community are weakly interconnected._
- **Why does `EchoCanceller` connect `VoiceActivityDetector` to `go_pkg_context`, `speexdsp/config.go`, `fakeEchoCanceller`, `capturePipeline`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `ConversationID` be split into smaller, more focused modules?**
  _Cohesion score 0.07575757575757576 - nodes in this community are weakly interconnected._