# Graph Report - Lily  (2026-12-24)

## Corpus Check
- 269 files · ~303,480 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 4117 nodes · 16812 edges · 156 communities (143 shown, 13 thin omitted)
- Extraction: 78% EXTRACTED · 22% INFERRED · 0% AMBIGUOUS · INFERRED: 3690 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `08fadd52`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- ParamSpec
- model_test.go
- MessageID
- ProfileID
- conversation/app/service_test.go
- ConversationID
- llm/openai/openai_test.go
- wailsBackend.ts
- Settings
- .Get
- Profile
- EngineType
- unavailableVoiceBackend
- MockBackend
- fakeSTTFactory
- fakeSettingsBackend
- Service
- backend.ts
- newTestEnv
- .waitFor
- kinds
- go_pkg_context
- testing.T
- Button
- SecretStatus
- newVoiceBackend
- package.json
- context.Context
- testEnv
- settings/app/service_test.go
- voice/domain/events.go
- ChatChunk
- New
- Service
- Backend
- speexdsp_cgo_test.go
- .Synthesize
- .disableMic
- fakePlaybackStream
- e2eSink
- segmenter_test.go
- encoding/json.RawMessage
- ProfileForm.tsx
- New
- Resample
- with
- dto.go
- newSampleQueue
- capturePipeline
- fakeCaptureStream
- VoiceActivityDetector
- NewConversationID
- frameQueue
- log/slog.Logger
- GenerationParams
- SynthesizeRequest
- db_test.go
- newFixture
- time.Time
- conversation_repository_test.go
- profilesStore.ts
- SettingsServiceModule
- requireORT
- ModelProfile
- config/config.go
- .OpenCapture
- sync.Once
- AudioChunk
- Message
- net/http.Response
- recordingSink
- Conversation
- replyRun
- ReferenceRing
- logging_test.go
- NewService
- newTestStore
- .Push
- EventSink
- compilerOptions
- bootstrap/secrets.go
- NewVoiceService
- DialogueEvent
- eventBuffer
- DialogueStream
- VoiceConversationCreatedEvent
- sentence.go
- captureLogHandler
- testSignal
- voice_session_test.go
- components.json
- context.CancelFunc
- config/config_test.go
- materializeEmbeddedModel
- newTestCaptureStream
- sync.Mutex
- sequenceSink
- ReplyEvent
- updates
- playbackStream
- .Get
- collect
- TestPhraseQueueBackpressure
- gatedSink
- build.sh
- fakeEchoFactory
- listDevices
- NewService
- .Emit
- VoiceState
- vars
- tasks
- resolveLibraryPath
- fakeDialogue
- .SpeechEnded
- .golangci.yml
- task
- shutdown.go
- fakeDecisionModel
- rules
- exclusions
- includes
- AudioDevices
- linters
- adapter_test.go
- fetch:onnxruntime
- vite-env.d.ts
- conversation-boundaries
- conversation-domain-isolation
- domain-purity
- engines-purity
- platform-purity
- VoiceReplyFailedEvent
- .Process
- voice-domain-isolation
- fetch-onnxruntime.ps1
- build:server
- package
- run
- run:server
- setup:docker
- github.com/lynvael/Lily
- sync.Mutex
- audio-purity
- settings-app-boundaries
- toEngineCapabilitiesDTO
- .New
- NewSegmenter
- buildRequestBody
- VoiceReplyDoneEvent
- fakeFactory
- rotatingWriter
- DecisionDescriptor
- NewStore
- lockedBuffer

## God Nodes (most connected - your core abstractions)
1. `Service` - 125 edges
2. `newTestEnv()` - 112 edges
3. `ProfileID` - 111 edges
4. `Conversation` - 66 edges
5. `MockBackend` - 64 edges
6. `ConversationID` - 63 edges
7. `SettingsScreen()` - 59 edges
8. `Settings` - 59 edges
9. `Profile` - 58 edges
10. `createConversation()` - 54 edges

## Surprising Connections (you probably didn't know these)
- `suppressionFor()` --references--> `NoiseSuppression`  [EXTRACTED]
  adapters/aec/speexdsp/config.go → internal/voice/ports/echo.go
- `TestAECEndToEndWithRealAdapter()` --calls--> `NewFactory()`  [EXTRACTED]
  internal/bootstrap/aec_e2e_test.go → adapters/aec/speexdsp/config.go
- `newVoiceBackend()` --calls--> `NewFactory()`  [EXTRACTED]
  internal/bootstrap/voice_cgo.go → adapters/aec/speexdsp/config.go
- `runCanceller()` --references--> `EchoStats`  [EXTRACTED]
  adapters/aec/speexdsp/fixture_cgo_test.go → internal/voice/ports/echo.go
- `baseConfig()` --references--> `ArbiterConfig`  [EXTRACTED]
  adapters/arbiter/decision/arbiter_test.go → internal/voice/ports/ports.go

## Import Cycles
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/params_test.go -> internal/engines/registry_test.go -> internal/engines/params_test.go`
- 2-file cycle: `adapters/arbiter/decision/arbiter_test.go -> adapters/arbiter/decision/context_window_test.go -> adapters/arbiter/decision/arbiter_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/idle_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/idle_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/idle_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/ids_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/ids_test.go`
- 2-file cycle: `adapters/llm/openai/openai_test.go -> adapters/llm/openai/profile_test.go -> adapters/llm/openai/openai_test.go`
- 2-file cycle: `adapters/secrets/keyring/keyring_other_test.go -> adapters/secrets/keyring/keyring_windows_smoke_test.go -> adapters/secrets/keyring/keyring_other_test.go`
- 2-file cycle: `adapters/secrets/keyring/keyring_other_test.go -> adapters/secrets/keyring/keyring_windows_test.go -> adapters/secrets/keyring/keyring_other_test.go`
- 2-file cycle: `adapters/secrets/keyring/keyring_windows_smoke_test.go -> adapters/secrets/keyring/keyring_windows_test.go -> adapters/secrets/keyring/keyring_windows_smoke_test.go`
- 2-file cycle: `adapters/settings/file/profiles_test.go -> adapters/settings/file/store_test.go -> adapters/settings/file/profiles_test.go`
- 2-file cycle: `internal/settings/domain/profile_test.go -> internal/settings/domain/settings_test.go -> internal/settings/domain/profile_test.go`
- 2-file cycle: `internal/audio/playback_converter_test.go -> internal/audio/reference_contract_test.go -> internal/audio/playback_converter_test.go`
- 2-file cycle: `adapters/stt/openai/openai_test.go -> adapters/stt/openai/profile_test.go -> adapters/stt/openai/openai_test.go`
- 2-file cycle: `adapters/tts/omnivoice/omnivoice_test.go -> adapters/tts/omnivoice/profile_test.go -> adapters/tts/omnivoice/omnivoice_test.go`
- 2-file cycle: `adapters/tts/openai/openai_test.go -> adapters/tts/openai/profile_test.go -> adapters/tts/openai/openai_test.go`

## Communities (156 total, 13 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.05
Nodes (64): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+56 more)

### Community 1 - "ParamSpec"
Cohesion: 0.12
Nodes (17): floatPtr(), paramSpecs(), TestTTSDescriptor(), TTSDescriptor(), floatSpecPtr(), paramSpecs(), TestOmnivoiceDescriptorSchema(), ParamKind (+9 more)

### Community 2 - "model_test.go"
Cohesion: 0.30
Nodes (20): buildModel(), testConfig(), TestDecisionModelBadRequestSnippet(), TestDecisionModelBodyTooLarge(), TestDecisionModelCloseIdempotent(), TestDecisionModelContextAlreadyCanceled(), TestDecisionModelContextTimeout(), TestDecisionModelContextWindow() (+12 more)

### Community 3 - "MessageID"
Cohesion: 0.10
Nodes (26): eventRecordingStore, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyFailed, AssistantReplyStarted, Conversation, ConversationCreated, MessageID (+18 more)

### Community 4 - "ProfileID"
Cohesion: 0.15
Nodes (14): contextWindow(), withContextError(), fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory (+6 more)

### Community 5 - "conversation/app/service_test.go"
Cohesion: 0.20
Nodes (24): createConversation(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation(), TestListConversations() (+16 more)

### Community 6 - "ConversationID"
Cohesion: 0.12
Nodes (14): conversationLock, generation, toolCallAccumulator, buildHistory(), effectiveSystemPrompt(), ReplyStream, Service, TestConversationLockRefCount() (+6 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.10
Nodes (47): Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler(), TestCloseIdempotent() (+39 more)

### Community 8 - "wailsBackend.ts"
Cohesion: 0.07
Nodes (11): createWailsBackend(), loadChatService(), loadSettingsService(), loadVoiceService(), normalizeAudioDevice(), normalizeProfile(), normalizeSecretStatus(), normalizeSettings() (+3 more)

### Community 9 - "Settings"
Cohesion: 0.10
Nodes (30): Settings, SettingsUpdated, cleanupMissingReferences(), fakeStore, TestServiceDeleteProfileInUse(), TestServiceLoadCleansMissingReferences(), TestServiceLoadCleanupPreservesRetortPrompt(), TestServiceSaveErrorPreservesState() (+22 more)

### Community 10 - ".Get"
Cohesion: 0.14
Nodes (10): New(), newBackend(), TestNonWindowsBackendUnavailable(), newBackend(), TestWindowsKeyringSmoke(), TestWindowsBackendValidatesBeforeWinAPI(), reachableKeyring, unavailableKeyring (+2 more)

### Community 11 - "Profile"
Cohesion: 0.05
Nodes (67): LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), writeFileAtomic(), NewProfileStore() (+59 more)

### Community 12 - "EngineType"
Cohesion: 0.10
Nodes (10): fakeEngineCatalog, ProfileInUseError, ProfileUsage, fakeEngineCatalog, profileLookup, registryFactory, Descriptor, EngineType (+2 more)

### Community 13 - "unavailableVoiceBackend"
Cohesion: 0.14
Nodes (4): VoiceStatus, unavailableVoiceBackend, TestUnavailableVoiceBackend(), fakeVoiceBackend

### Community 14 - "MockBackend"
Cohesion: 0.06
Nodes (13): ProfileFormProps, Conversation, EngineProfile, ProfileInput, SecretStatus, VoiceInterruptionEvent, delay(), deriveSecretRef() (+5 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.14
Nodes (9): TestFactoryRegistryBuild(), fakeSTTFactory, fakeTranscriber, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest (+1 more)

### Community 16 - "fakeSettingsBackend"
Cohesion: 0.06
Nodes (19): DefaultModelPatch, GenerationParamsPatch, ptr(), TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateDefaultModel() (+11 more)

### Community 17 - "Service"
Cohesion: 0.09
Nodes (9): captureAttempt, ensurePlaybackResult, pendingToolCall, sttResult, turnFailure, turnState, Service, errorText() (+1 more)

### Community 18 - "backend.ts"
Cohesion: 0.03
Nodes (70): ADR-0006, root, rootElement, AudioDevice, AudioDevices, ConversationCreatedEvent, ConversationSummary, createBackend() (+62 more)

### Community 19 - "newTestEnv"
Cohesion: 0.09
Nodes (40): TestRepeatedCyclesNoGoroutineLeak(), TestVolumeWhileUnavailableAndStopIdempotent(), TestBargeInToggleResetsVADAndSegmenter(), TestDefaultArbiterTimeout(), TestEventQueueIsBoundedAndDoesNotBlockCommandLoop(), TestSinkPanicIsRecovered(), TestStopGateDrainsReturnedStream(), TestCaptureDeviceSelection() (+32 more)

### Community 20 - ".waitFor"
Cohesion: 0.21
Nodes (47): fakeMessage, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply(), TestBargeInTranscriptionFailedKeepsReply() (+39 more)

### Community 21 - "kinds"
Cohesion: 0.32
Nodes (20): newRequestsRecorder(), scriptedToolCallChunk(), kinds(), setupWithOptions(), TestSendMessageToolDefinitions(), TestSendMessageToolLoopAccumulatesMultipleCalls(), TestSendMessageToolLoopCancelBetweenRounds(), TestSendMessageToolLoopCancelDuringToolExecute() (+12 more)

### Community 22 - "go_pkg_context"
Cohesion: 0.08
Nodes (54): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+46 more)

### Community 23 - "testing.T"
Cohesion: 0.06
Nodes (60): TestDefaultPrompts(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles(), TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(), TestProfileStoreRoundTrip() (+52 more)

### Community 24 - "Button"
Cohesion: 0.12
Nodes (32): App(), AppSidebar(), NAV_ITEMS, ThemeToggle(), Button(), buttonVariants, Textarea(), ChatScreen() (+24 more)

### Community 25 - "SecretStatus"
Cohesion: 0.08
Nodes (22): TestServiceSecrets(), validateSecretRef(), degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend(), TestProfilesServiceCreateProfile() (+14 more)

### Community 26 - "newVoiceBackend"
Cohesion: 0.23
Nodes (14): New(), TestNewValidation(), WithDecisionTimeout(), WithLogger(), voiceCloser, voiceDependencies, Arbiter, Option (+6 more)

### Community 27 - "package.json"
Cohesion: 0.05
Nodes (54): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, @wailsio/runtime@3.1.0 (+46 more)

### Community 28 - "context.Context"
Cohesion: 0.04
Nodes (31): staticSecrets, staticSecrets, fakeArbiter, fakePreferences, fakeProfileStore, e2ePrefs, engineSecretResolver, fakeProfileStore (+23 more)

### Community 29 - "testEnv"
Cohesion: 0.08
Nodes (15): controlledReplyStream, fakeVADFactory, testEnv, turnFailureKind, TestCaptureBufferDropsFramesAndCountsLoss(), TestBargeInFalseDropsFramesDuringSpeaking(), playbackStreams(), newControlledReplyStream() (+7 more)

### Community 30 - "settings/app/service_test.go"
Cohesion: 0.07
Nodes (53): paramsFromDomain(), fakeSecretStore, testService, GenerationParams, modelProfileDTO, paramsDTO, settingsDTO, TestGenerationParamsValidate() (+45 more)

### Community 31 - "voice/domain/events.go"
Cohesion: 0.05
Nodes (24): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+16 more)

### Community 32 - "ChatChunk"
Cohesion: 0.06
Nodes (16): mapFinishReason(), parseChunk(), blockingChatStream, blockingStream, cancelThenEOFStream, contextAwareStream, ignoreCancelStream, memStream (+8 more)

### Community 33 - "New"
Cohesion: 0.13
Nodes (48): acceptForFormat(), TestTimeoutConfiguration(), New(), assertFixtureClip(), captureTTSRequest(), encodePCMSamples(), fixturePCM(), fixtureWAV() (+40 more)

### Community 34 - "Service"
Cohesion: 0.16
Nodes (11): discardLogger(), newTestSettingsService(), TestRegistryFactoryResolvesProfile(), TestSettingsSelectArbiterProfileWithEngineCatalog(), Service, New(), TestServiceUpdateVoiceSettings(), TestServiceUpdateVoiceSettingsSaveError() (+3 more)

### Community 36 - "speexdsp_cgo_test.go"
Cohesion: 0.06
Nodes (73): absInt(), defaultAlignConfig(), estimateLag(), frameRMS(), newAligner(), newEstimateScratch(), newSampleHistory(), samplesToDuration() (+65 more)

### Community 37 - ".Synthesize"
Cohesion: 0.11
Nodes (31): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), assertFixtureClip(), captureTTSRequest(), fixtureWAV() (+23 more)

### Community 38 - ".disableMic"
Cohesion: 0.19
Nodes (23): TestCaptureResampleAndDownmix(), newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious(), constantSamples() (+15 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.07
Nodes (14): fakeAudioOutput, fakePlaybackStream, playbackReference, playbackRun, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream() (+6 more)

### Community 40 - "e2eSink"
Cohesion: 0.13
Nodes (6): blockingSink, panicOnceSink, VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 41 - "segmenter_test.go"
Cohesion: 0.28
Nodes (13): DefaultSegmenterConfig(), samplesDuration(), concat(), constFrame(), rep(), TestSegmenterConfigValidate(), TestSegmenterEmptyFrameIsIgnored(), TestSegmenterIncludesFullExitFrameWithZeroPad() (+5 more)

### Community 42 - "encoding/json.RawMessage"
Cohesion: 0.11
Nodes (20): newStreamError(), parseStreamError(), scalarString(), streamErrorSentinel(), Params, parseParams(), TestValidateProfile(), validOmnivoiceProfile() (+12 more)

### Community 43 - "ProfileForm.tsx"
Cohesion: 0.13
Nodes (31): SecretBadge(), PROFILE_TYPES, ProfileForm(), clearFeedback(), onEngineChange(), onParamChange(), onTypeChange(), SecretSection() (+23 more)

### Community 44 - "New"
Cohesion: 0.16
Nodes (26): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), normalizeLanguage(), resolveLanguage(), TestCloseIdempotent() (+18 more)

### Community 45 - "Resample"
Cohesion: 0.07
Nodes (49): Clip, PlaybackConverter, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix(), TestUpmixDownmixRoundTrip() (+41 more)

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.07
Nodes (28): AudioDevice, AudioDevices, Conversation, ConversationCreatedPayload, ConversationSummary, EngineCapabilities, EngineDescriptor, EngineProfile (+20 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.23
Nodes (14): TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext(), TestSampleQueueWaitEmptyBroadcastsToAllWaiters(), TestSampleQueueWrapsAround(), TestSampleQueueWriteBlocksAndResumes(), TestSampleQueueWriteHonoursContext() (+6 more)

### Community 49 - "capturePipeline"
Cohesion: 0.15
Nodes (11): captureEchoStage, captureFramer, capturePipeline, Resampler, TestResamplerEmptyAndReset(), newCaptureFramer(), segmentLevel(), TestSegmentLevel() (+3 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.11
Nodes (8): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest

### Community 51 - "VoiceActivityDetector"
Cohesion: 0.09
Nodes (9): fakeVAD, openedCapture, e2eVAD, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter() (+1 more)

### Community 52 - "NewConversationID"
Cohesion: 0.12
Nodes (23): dialogueAdapter, mapDialogueError(), NewConversationID(), NewMessageID(), ParseConversationID(), TestNewIDs(), errorText(), NewChatService() (+15 more)

### Community 53 - "frameQueue"
Cohesion: 0.20
Nodes (8): captureDataProc(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestFrameQueueDropsOnOverflow(), newFrameQueue(), captureSource, frameQueue, playbackSource

### Community 54 - "log/slog.Logger"
Cohesion: 0.09
Nodes (29): NewDecisionModel(), config, config, NewTranscriber(), WithLogger(), NewSynthesizer(), WithLogger(), config (+21 more)

### Community 55 - "GenerationParams"
Cohesion: 0.06
Nodes (52): buildRequestBody(), toMessageDTO(), toToolDTO(), AppTool, createConversationTool, fakeTool, memTool, overlayRegistry (+44 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.11
Nodes (11): newClipStream(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, newFakeTTSFactory(), clipStream, AudioClip (+3 more)

### Community 57 - "db_test.go"
Cohesion: 0.20
Nodes (19): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+11 more)

### Community 58 - "newFixture"
Cohesion: 0.22
Nodes (21): baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors(), TestDecideInputValidation() (+13 more)

### Community 59 - "time.Time"
Cohesion: 0.22
Nodes (12): VoiceSession, capturingSession(), listeningSession(), newSession(), speakingSession(), TestVoiceSessionInvalidTransitionMessage(), TestVoiceSessionNoSpeechDetected(), TestVoiceSessionPullEvents() (+4 more)

### Community 60 - "conversation_repository_test.go"
Cohesion: 0.22
Nodes (27): NewConversationRepository(), syncMessages(), assertConversationStored(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation() (+19 more)

### Community 61 - "profilesStore.ts"
Cohesion: 0.29
Nodes (10): MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions, ProfilesSnapshot, applySecretStatus() (+2 more)

### Community 62 - "SettingsServiceModule"
Cohesion: 0.09
Nodes (12): onConfirmDelete(), renderProfile(), onSubmit(), Settings, UpdateDefaultModelArgs, errorMessage(), SettingsServiceModule, hasUpdates() (+4 more)

### Community 63 - "requireORT"
Cohesion: 0.15
Nodes (17): cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames(), TestDetectorCloseIsIdempotent() (+9 more)

### Community 64 - "ModelProfile"
Cohesion: 0.27
Nodes (6): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, ProfileProvider

### Community 65 - "config/config.go"
Cohesion: 0.17
Nodes (10): Config, scalarConfig, staticProvider, ConfigFilePath(), DefaultConfigDir(), EnvFilePath(), Load(), LogFilePath() (+2 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.13
Nodes (14): newSSEStream(), newPCMStream(), blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody(), TestIdleTimeoutReaderActiveReadsResetTimer(), TestIdleTimeoutReaderCloseStopsTimerAndUnblocksRead() (+6 more)

### Community 68 - "AudioChunk"
Cohesion: 0.25
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 69 - "Message"
Cohesion: 0.15
Nodes (13): getConversation(), parseRole(), parseStatus(), restoreMessage(), Message, MessageStatus, Role, RestoreConversation() (+5 more)

### Community 70 - "net/http.Response"
Cohesion: 0.10
Nodes (20): mapBadRequestError(), mapStatusError(), rejectsTools(), headerTransport, streamErrorDetail(), mapStatusError(), captureSTTRequest(), headerTransport (+12 more)

### Community 72 - "Conversation"
Cohesion: 0.10
Nodes (15): memStore, SendMessageCommand, SendUserMessagesCommand, dialogueMemStore, ConversationID, newDialogueMemStore(), newTestDialogueAdapter(), TestDialogueAdapter() (+7 more)

### Community 74 - "ReferenceRing"
Cohesion: 0.21
Nodes (15): ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate(), TestReferenceReaderUnderrunIsSilence() (+7 more)

### Community 75 - "logging_test.go"
Cohesion: 0.24
Nodes (19): New(), NewWithFile(), captureStderr(), logAllLevels(), readLogFile(), TestNew(), TestNewStderrLevels(), TestNewWithFileAppendsAcrossReopen() (+11 more)

### Community 76 - "NewService"
Cohesion: 0.25
Nodes (12): newFakeStore(), testProfile(), TestRecoverInterruptedGenerations(), TestRecoverInterruptedGenerationsErrors(), Option, NewService(), TestSendMessageDirective(), TestSendMessageErrors() (+4 more)

### Community 77 - "newTestStore"
Cohesion: 0.53
Nodes (6): keyringOrNil(), newTestStore(), TestStoreDelete(), TestStoreResolve(), TestStoreSet(), TestStoreStatus()

### Community 78 - ".Push"
Cohesion: 0.24
Nodes (7): newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), EventRecord, EventSpool

### Community 79 - "EventSink"
Cohesion: 0.13
Nodes (10): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction() (+2 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 82 - "NewVoiceService"
Cohesion: 0.14
Nodes (11): NewVoiceService(), boolText(), floatText(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic(), TestVoiceServiceGetAudioDevices(), TestVoiceServiceGetVoiceStatus(), TestVoiceServiceMicMonitor() (+3 more)

### Community 83 - "DialogueEvent"
Cohesion: 0.10
Nodes (10): countingDialogueStream, fakeReplyStream, replyOrErr, sequenceReplyStream, dialogueStream, e2eDialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind() (+2 more)

### Community 84 - "eventBuffer"
Cohesion: 0.26
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "DialogueStream"
Cohesion: 0.20
Nodes (7): hookDialogue, e2eDialogue, formatConversationContext(), drainReplyStream(), Dialogue, DialogueMessage, DialogueStream

### Community 87 - "sentence.go"
Cohesion: 0.21
Nodes (15): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), firstBoundary(), isClosingRune(), isTerminator(), NewSentenceSplitter() (+7 more)

### Community 88 - "captureLogHandler"
Cohesion: 0.21
Nodes (4): capturedLogRecord, captureLogHandler, parseLevel(), fanoutHandler

### Community 89 - "testSignal"
Cohesion: 0.33
Nodes (9): Frame, Framer, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush(), TestFramerReset(), TestFramerWrite(), testSignal() (+1 more)

### Community 90 - "voice_session_test.go"
Cohesion: 0.24
Nodes (16): Transcript, Event, NewTranscript(), TestNewTranscript(), arbitratingSession(), bargeInCapturingSession(), bargeInTranscribingSession(), eventNames() (+8 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "context.CancelFunc"
Cohesion: 0.13
Nodes (8): enableState, micMonitorMode, micMonitorRun, micMonitorState, microphoneUnavailable(), micLevelSmooth(), TestMicLevelSmooth(), CaptureStream

### Community 93 - "config/config_test.go"
Cohesion: 0.29
Nodes (14): load(), TestDefaultDBPath(), TestLoadBrokenJSON(), TestLoadEnvFileOverrides(), TestLoadEnvFileUnknownKeysIgnored(), TestLoadEnvOnly(), TestLoadEnvOverrides(), TestLoadJSONBeatenByEnvFile() (+6 more)

### Community 94 - "materializeEmbeddedModel"
Cohesion: 0.13
Nodes (19): callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), TestMain(), TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestModelFileChecksum() (+11 more)

### Community 95 - "newTestCaptureStream"
Cohesion: 0.29
Nodes (11): captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames(), TestCaptureStreamFramePoolIsBoundedAndRecycles(), TestCaptureStreamQueueCapacityIsEight(), TestCaptureStreamReadAfterCloseIgnoresBufferedFrames() (+3 more)

### Community 96 - "sync.Mutex"
Cohesion: 0.36
Nodes (4): fakeChatModel, requestLog, ChatRequest, ChatStream

### Community 97 - "sequenceSink"
Cohesion: 0.15
Nodes (3): countingSink, sequenceSink, VoiceReplyDeltaEvent

### Community 98 - "ReplyEvent"
Cohesion: 0.23
Nodes (8): ReplyEvent, ReplyEventKind, sendAndCollectAsync(), TestReplyStreamCancelWhileEmitBlocked(), TestReplyStreamCloseDropsNonTerminalWhenFull(), TestReplyStreamCloseWithoutReadingReleasesConversation(), waitCollected(), scriptedReplyStream

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - ".Get"
Cohesion: 0.23
Nodes (9): mapReadError(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef(), validateValue() (+1 more)

### Community 102 - "collect"
Cohesion: 0.36
Nodes (11): compactProfile(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetDropsTools(), TestSendMessageContextBudgetFailsBeforeStream(), TestSendMessageContextBudgetSystemPromptTooLarge() (+3 more)

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.20
Nodes (15): containsFloat(), itoa(), newCountingDialogueStream(), TestInitialVolumeAndLiveSetVolume(), TestPhraseQueueBackpressure(), Option, TestNewServiceValidation(), WithArbiterTimeout() (+7 more)

### Community 104 - "gatedSink"
Cohesion: 0.27
Nodes (3): gatedSink, newGatedSink(), TestRunEventsFinalDrainIncludesSpill()

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "fakeEchoFactory"
Cohesion: 0.31
Nodes (4): echoCancellerSnapshot, fakeEchoCanceller, fakeEchoFactory, EchoStats

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 108 - "NewService"
Cohesion: 0.31
Nodes (6): NewService(), TestNewVoiceSession(), TestVoiceSessionBargeInWithArbiter(), TestVoiceSessionBargeInWithoutArbiter(), TestVoiceSessionInterruptedRequiresMic(), TestVoiceSessionTranscriptReadyRejectsEmptyTranscript()

### Community 109 - ".Emit"
Cohesion: 0.27
Nodes (6): VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 110 - "VoiceState"
Cohesion: 0.31
Nodes (6): InterruptionDecision, outcome, VoiceState, decisionTarget(), TestVoiceSessionInterruptionDecidedRejectsInvalidDecision(), transcriptTarget()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "resolveLibraryPath"
Cohesion: 0.39
Nodes (8): setExecutablePath(), TestResolveRuntimeLibraryErrors(), TestResolveRuntimeLibraryFromExecutableDirectory(), TestResolveRuntimeLibraryIgnoresWorkingDirectory(), TestResolveRuntimeLibraryUsesArgumentAndEnvironment(), defaultLibraryName(), existingFile(), resolveLibraryPath()

### Community 114 - "fakeDialogue"
Cohesion: 0.20
Nodes (6): dialogueRequest, fakeConversation, fakeDialogue, replyScript, newFakeDialogue(), newFakeReplyStream()

### Community 115 - ".SpeechEnded"
Cohesion: 0.36
Nodes (6): SpeechSegment, SpeechSegmentCaptured, NewSpeechSegment(), TestNewSpeechSegment(), TestVoiceSessionEventPayloads(), TestVoiceSessionSpeechEndedRejectsInvalidSegment()

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 118 - "shutdown.go"
Cohesion: 0.20
Nodes (4): appEmitter, shutdownWatcher, TestWatchContext(), watchContext()

### Community 119 - "fakeDecisionModel"
Cohesion: 0.31
Nodes (6): containsOption(), validateRequest(), fakeDecisionModel, DecisionQuestion, DecisionRequest, DecisionResult

### Community 120 - "rules"
Cohesion: 0.20
Nodes (10): deny, files, rules, adapters-boundaries, settings-domain-isolation, voice-boundaries, deny, files (+2 more)

### Community 121 - "exclusions"
Cohesion: 0.29
Nodes (8): generated, paths, presets, rules, exclusions, exclusions, linters, path

### Community 122 - "includes"
Cohesion: 0.29
Nodes (7): includes, android, common, darwin, ios, linux, windows

### Community 124 - "linters"
Cohesion: 0.40
Nodes (5): linters, default, enable, settings, depguard

### Community 125 - "adapter_test.go"
Cohesion: 0.23
Nodes (7): decodePlaybackF32(), TestPlaybackSourceFillNoAllocs(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), countingReference, recordingReference, RenderReference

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

### Community 134 - ".Process"
Cohesion: 0.42
Nodes (3): ProcessResult, Segmenter, segmenterState

### Community 135 - "voice-domain-isolation"
Cohesion: 0.67
Nodes (3): voice-domain-isolation, deny, files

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

### Community 143 - "sync.Mutex"
Cohesion: 0.20
Nodes (4): trackingReplyStream, transcriptScript, dialogueChatFactory, dialogueChatModel

### Community 144 - "audio-purity"
Cohesion: 0.67
Nodes (3): deny, files, audio-purity

### Community 145 - "settings-app-boundaries"
Cohesion: 0.67
Nodes (3): settings-app-boundaries, deny, files

### Community 146 - "toEngineCapabilitiesDTO"
Cohesion: 0.20
Nodes (7): Capabilities, copyFloatPtr(), copyInts(), copyStrings(), toEngineCapabilitiesDTO(), toEngineDescriptorDTO(), toParamSpecDTO()

### Community 147 - ".New"
Cohesion: 0.33
Nodes (7): NewFactory(), TestDetectorSessionsAreIndependent(), TestFactoryMissingAndMismatchedModel(), TestFactoryNewRequiresContext(), WithModelPath(), Factory, Option

### Community 148 - "NewSegmenter"
Cohesion: 0.53
Nodes (4): SegmenterConfig, durationSamples(), finite(), NewSegmenter()

### Community 149 - "buildRequestBody"
Cohesion: 0.29
Nodes (8): buildRequestBody(), normalizeLanguage(), normalizeParams(), parseParams(), resolveFormat(), responseFormatOrDefault(), validateSpeed(), Params

### Community 151 - "fakeFactory"
Cohesion: 0.36
Nodes (8): Factory, fakeEngine, TestRegistryValidateProfile(), fakeFactory(), llmDescriptor(), TestRegistryBuild(), TestRegistryList(), TestRegistryRegister()

### Community 153 - "DecisionDescriptor"
Cohesion: 0.33
Nodes (6): DecisionDescriptor(), floatPtr(), ValidateDecisionProfile(), TestDecisionDescriptor(), testProfile(), TestValidateDecisionProfile()

### Community 154 - "NewStore"
Cohesion: 0.40
Nodes (5): newSecretStore(), LoadDotEnv(), NewStore(), TestLoadDotEnv(), TestStoreKeyringAvailable()

## Knowledge Gaps
- **3 isolated node(s):** `ADR-0006`, `github.com/lynvael/Lily`, `CGO_ENABLED`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 468 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **13 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `MessageID`, `Profile`, `unavailableVoiceBackend`, `go_pkg_context`, `context.Context`, `fakePlaybackStream`, `capturePipeline`, `VoiceActivityDetector`, `frameQueue`, `log/slog.Logger`, `SynthesizeRequest`, `time.Time`, `ReferenceRing`, `eventBuffer`, `context.CancelFunc`, `gatedSink`, `NewService`, `AudioDevices`, `sync.Mutex`?**
  _High betweenness centrality (0.040) - this node is a cross-community bridge._
- **Are the 101 inferred relationships involving `newTestEnv()` (e.g. with `TestCaptureBufferDropsFramesAndCountsLoss()` and `TestCaptureResampleAndDownmix()`) actually correct?**
  _`newTestEnv()` has 101 INFERRED edges - model-reasoned connections that need verification._
- **What connects `ADR-0006`, `github.com/lynvael/Lily`, `CGO_ENABLED` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.053303471444568866 - nodes in this community are weakly interconnected._
- **Why does `TestAECEndToEndWithRealAdapter()` connect `VoiceActivityDetector` to `unavailableVoiceBackend`, `Service`, `newTestEnv`, `go_pkg_context`, `testing.T`, `Service`, `speexdsp_cgo_test.go`, `.disableMic`, `fakePlaybackStream`, `e2eSink`, `fakeCaptureStream`, `DialogueStream`, `NewService`?**
  _High betweenness centrality (0.014) - this node is a cross-community bridge._
- **Should `ParamSpec` be split into smaller, more focused modules?**
  _Cohesion score 0.12418300653594772 - nodes in this community are weakly interconnected._
- **Why does `testEnv` connect `testEnv` to `ProfileID`, `fakeSTTFactory`, `newTestEnv`, `.waitFor`, `go_pkg_context`, `testing.T`, `context.Context`, `speexdsp_cgo_test.go`, `.disableMic`, `fakePlaybackStream`, `fakeCaptureStream`, `SynthesizeRequest`, `recordingSink`, `EventSink`, `DialogueStream`, `fakeDialogue`, `AudioDevices`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._