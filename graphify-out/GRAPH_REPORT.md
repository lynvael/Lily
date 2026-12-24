# Graph Report - Lily  (2026-12-24)

## Corpus Check
- 269 files · ~303,417 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 4118 nodes · 16642 edges · 146 communities (134 shown, 12 thin omitted)
- Extraction: 78% EXTRACTED · 22% INFERRED · 0% AMBIGUOUS · INFERRED: 3663 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `970f2e3d`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice_test.go
- buildModel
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
- aec_e2e_test.go
- context.Context
- Service
- backend.ts
- newTestEnv
- .waitFor
- app.go
- go_pkg_context
- testing.T
- Button
- SecretStatus
- newVoiceBackend
- package.json
- .Get
- testEnv
- settings/app/service_test.go
- voice/domain/events.go
- ChatChunk
- New
- .Resolve
- Backend
- speexdsp/config.go
- .Synthesize
- .disableMic
- fakePlaybackStream
- e2eSink
- NewSegmenter
- go_pkg_time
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
- SettingsService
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
- align_test.go
- net/http.Response
- recordingSink
- Conversation
- monitor_test.go
- captureEchoStage
- logging_test.go
- align.go
- Store
- .Push
- EventSink
- compilerOptions
- go_pkg_fmt
- NewVoiceService
- fakeDialogue
- eventBuffer
- DialogueStream
- VoiceConversationCreatedEvent
- sentence.go
- speexdsp_cgo_test.go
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
- findRepoFile
- TestPhraseQueueBackpressure
- gatedSink
- build.sh
- fakePreferences
- listDevices
- VoiceReplyCancelledEvent
- .Emit
- .InterruptionDecided
- vars
- tasks
- resolveLibraryPath
- TestAECEndToEndWithRealAdapter
- .TranscriptReady
- .golangci.yml
- task
- shutdown.go
- .ContextWindowTokens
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
- fakeVADFactory
- voice-domain-isolation
- fetch-onnxruntime.ps1
- build:server
- package
- run
- run:server
- setup:docker
- github.com/lynvael/Lily
- SettingsUpdated
- audio-purity
- settings-app-boundaries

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
- `New()` --calls--> `ClientWithTimeout()`  [EXTRACTED]
  adapters/llm/openai/openai.go → internal/platform/httpx/httpx.go
- `New()` --calls--> `OrDefaultLogger()`  [EXTRACTED]
  adapters/llm/openai/openai.go → internal/platform/httpx/httpx.go
- `NewChatModel()` --references--> `BuildConfig`  [EXTRACTED]
  adapters/llm/openai/openai.go → internal/engines/engines.go
- `NewChatModel()` --calls--> `OrDefaultClient()`  [EXTRACTED]
  adapters/llm/openai/openai.go → internal/platform/httpx/httpx.go
- `NewChatModel()` --calls--> `OrDefaultLogger()`  [EXTRACTED]
  adapters/llm/openai/openai.go → internal/platform/httpx/httpx.go

## Import Cycles
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/ids_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/conversation_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/conversation_test.go`
- 2-file cycle: `internal/conversation/domain/ids_test.go -> internal/conversation/domain/params_test.go -> internal/conversation/domain/ids_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/params_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/engines/engines_test.go -> internal/engines/registry_test.go -> internal/engines/engines_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/idle_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/httpx_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/httpx_test.go`
- 2-file cycle: `internal/platform/httpx/idle_test.go -> internal/platform/httpx/transport_test.go -> internal/platform/httpx/idle_test.go`
- 2-file cycle: `adapters/llm/openai/openai_test.go -> adapters/llm/openai/profile_test.go -> adapters/llm/openai/openai_test.go`
- 2-file cycle: `adapters/settings/file/profiles_test.go -> adapters/settings/file/store_test.go -> adapters/settings/file/profiles_test.go`
- 2-file cycle: `internal/audio/playback_converter_test.go -> internal/audio/reference_contract_test.go -> internal/audio/playback_converter_test.go`
- 2-file cycle: `adapters/stt/openai/openai_test.go -> adapters/stt/openai/profile_test.go -> adapters/stt/openai/openai_test.go`
- 2-file cycle: `adapters/tts/omnivoice/omnivoice_test.go -> adapters/tts/omnivoice/profile_test.go -> adapters/tts/omnivoice/omnivoice_test.go`
- 2-file cycle: `adapters/tts/openai/openai_test.go -> adapters/tts/openai/profile_test.go -> adapters/tts/openai/openai_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/recovery_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/stream_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/fakes_test.go -> internal/conversation/app/tools_test.go -> internal/conversation/app/fakes_test.go`
- 2-file cycle: `internal/conversation/app/history_budget_service_test.go -> internal/conversation/app/service_test.go -> internal/conversation/app/history_budget_service_test.go`

## Communities (146 total, 12 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.06
Nodes (50): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+42 more)

### Community 1 - "voice_test.go"
Cohesion: 0.10
Nodes (45): allocateRuneBudgets(), buildState(), estimateTokens(), fillBudget(), minInt(), trimStateToWindow(), truncateContextTail(), truncateHeadRunes() (+37 more)

### Community 2 - "buildModel"
Cohesion: 0.06
Nodes (60): New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions(), TestDecideErrors() (+52 more)

### Community 3 - "MessageID"
Cohesion: 0.06
Nodes (37): parseRole(), parseStatus(), restoreMessage(), eventRecordingStore, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyFailed, AssistantReplyStarted (+29 more)

### Community 4 - "ProfileID"
Cohesion: 0.13
Nodes (19): contextWindow(), withContextError(), fakeChatFactory, memFactory, ProfileInUseError, ProfileUsage, e2eTTSFactory, engineCatalog (+11 more)

### Community 5 - "conversation/app/service_test.go"
Cohesion: 0.10
Nodes (74): ToolRegistry, newFakeStore(), newRequestsRecorder(), scriptedToolCallChunk(), testProfile(), compactProfile(), setupWindowed(), TestSendMessageContextBudgetClampsMaxTokens() (+66 more)

### Community 6 - "ConversationID"
Cohesion: 0.10
Nodes (14): conversationLock, generation, SendMessageCommand, SendUserMessagesCommand, dialogueStream, ConversationID, effectiveSystemPrompt(), ReplyStream (+6 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.13
Nodes (43): Config, Option, TestStreamTimeoutConfiguration(), New(), NewChatModel(), sampleRequest(), sseHandler(), TestCloseIdempotent() (+35 more)

### Community 8 - "wailsBackend.ts"
Cohesion: 0.04
Nodes (36): AudioDevice, EngineCapabilities, InterruptionDecision, ChatServiceModule, chatServiceModules, ConversationCreatedPayload, createWailsBackend(), firstLoader() (+28 more)

### Community 9 - "Settings"
Cohesion: 0.10
Nodes (36): New(), sampleSettings(), TestStoreSaveCreatesDirectory(), TestStoreSaveLoadRoundTrip(), TestStoreSaveOverwrites(), Settings, Store, DefaultGenerationParams() (+28 more)

### Community 10 - ".Get"
Cohesion: 0.14
Nodes (10): New(), newBackend(), TestNonWindowsBackendUnavailable(), newBackend(), TestWindowsKeyringSmoke(), TestWindowsBackendValidatesBeforeWinAPI(), reachableKeyring, unavailableKeyring (+2 more)

### Community 11 - "Profile"
Cohesion: 0.05
Nodes (52): ValidateDecisionProfile(), testProfile(), TestValidateDecisionProfile(), TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), writeFileAtomic(), NewProfileStore() (+44 more)

### Community 12 - "EngineType"
Cohesion: 0.06
Nodes (43): DecisionDescriptor(), floatPtr(), TestDecisionDescriptor(), LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), STTDescriptor(), TestSTTDescriptor() (+35 more)

### Community 13 - "unavailableVoiceBackend"
Cohesion: 0.14
Nodes (4): VoiceStatus, unavailableVoiceBackend, TestUnavailableVoiceBackend(), fakeVoiceBackend

### Community 14 - "MockBackend"
Cohesion: 0.08
Nodes (8): Conversation, VoiceInterruptionEvent, delay(), deriveSecretRef(), MockBackend, stillRunning(), tick(), now()

### Community 15 - "aec_e2e_test.go"
Cohesion: 0.17
Nodes (25): Params, parseParams(), Params, parseParams(), Clip, wavChunk, wavSpec, clampSample() (+17 more)

### Community 16 - "context.Context"
Cohesion: 0.07
Nodes (9): DefaultModelPatch, GenerationParamsPatch, noopVoiceCloser(), Service, TestServiceProfileValidationForSettings(), TestServiceUpdateVoiceSettingsSaveError(), TestServiceUpdateVoiceSettingsValidation(), fakeSettingsBackend (+1 more)

### Community 17 - "Service"
Cohesion: 0.10
Nodes (8): captureAttempt, ensurePlaybackResult, playbackRun, turnFailure, turnState, Service, errorText(), replyFailureText()

### Community 18 - "backend.ts"
Cohesion: 0.04
Nodes (52): FieldSpec, MAX_STOP_SEQUENCES, PARAM_FIELDS, ParamsDraft, ParamsFieldKey, validateParamsDraft(), validateParamsField(), validateStop() (+44 more)

### Community 19 - "newTestEnv"
Cohesion: 0.10
Nodes (32): TestCaptureBufferDropsFramesAndCountsLoss(), TestCaptureResampleAndDownmix(), TestRepeatedCyclesNoGoroutineLeak(), TestVolumeWhileUnavailableAndStopIdempotent(), TestPlaybackReferenceNilWithoutAEC(), TestBargeInFalseDropsFramesDuringSpeaking(), TestBargeInPreferredErrorKeepsLastValue(), TestBargeInToggleResetsVADAndSegmenter() (+24 more)

### Community 20 - ".waitFor"
Cohesion: 0.22
Nodes (49): fakeMessage, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply(), TestBargeInTranscriptionFailedKeepsReply() (+41 more)

### Community 21 - "app.go"
Cohesion: 0.47
Nodes (4): createConversationResult, ContextWindowReporter, ptr(), TestUpdateDefaultModelArgsJSONContract()

### Community 22 - "go_pkg_context"
Cohesion: 0.20
Nodes (7): MicLevelSink, voiceEventEnvelope, decodeEventData(), AudioDeviceLister, AudioInput, AudioOutput, VoiceActivityDetectorFactory

### Community 23 - "testing.T"
Cohesion: 0.05
Nodes (66): TestDefaultPrompts(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles(), TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(), TestProfileStoreSaveEmptyCatalog() (+58 more)

### Community 24 - "Button"
Cohesion: 0.12
Nodes (34): ADR-0006, App(), AppSidebar(), NAV_ITEMS, ThemeToggle(), Button(), buttonVariants, Textarea() (+26 more)

### Community 25 - "SecretStatus"
Cohesion: 0.11
Nodes (22): TestServiceSecrets(), validateSecretRef(), degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend(), TestProfilesServiceCreateProfile() (+14 more)

### Community 26 - "newVoiceBackend"
Cohesion: 0.26
Nodes (12): Dependencies, voiceCloser, voiceDependencies, newVoiceBackend(), clampVolume(), newUnavailableVoiceBackend(), newVoiceBackend(), readPlaybackVolume() (+4 more)

### Community 27 - "package.json"
Cohesion: 0.04
Nodes (55): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, @wailsio/runtime@3.1.0 (+47 more)

### Community 28 - ".Get"
Cohesion: 0.08
Nodes (7): fakeProfiles, e2ePrefs, settingsAudioProfiles, TestSettingsAudioProfiles(), newFakeProfiles(), ActiveAudioProfiles, AudioPreferences

### Community 29 - "testEnv"
Cohesion: 0.11
Nodes (16): testEnv, turnFailureKind, playbackStreams(), newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(), contains() (+8 more)

### Community 30 - "settings/app/service_test.go"
Cohesion: 0.08
Nodes (47): fakeSecretStore, testService, main(), registerEvents(), Run(), TestRunWithCanceledContextReturnsCleanly(), discardLogger(), newTestEngineCatalog() (+39 more)

### Community 31 - "voice/domain/events.go"
Cohesion: 0.06
Nodes (28): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+20 more)

### Community 32 - "ChatChunk"
Cohesion: 0.05
Nodes (19): mapFinishReason(), parseChunk(), blockingChatStream, blockingStream, cancelThenEOFStream, contextAwareStream, ignoreCancelStream, memStream (+11 more)

### Community 33 - "New"
Cohesion: 0.09
Nodes (56): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), normalizeLanguage(), normalizeParams(), parseParams(), resolveFormat() (+48 more)

### Community 34 - ".Resolve"
Cohesion: 0.08
Nodes (11): staticSecrets, staticSecrets, fakeSecretStore, secretStoreAdapter, failingSecrets, recordingSecrets, staticSecrets, mapSecretStoreError() (+3 more)

### Community 36 - "speexdsp/config.go"
Cohesion: 0.19
Nodes (20): defaultConfig(), NewFactory(), TestFactoryConfigValidation(), TestFactoryDefaults(), TestNewRequestValidation(), WithDenoise(), WithEchoSuppress(), WithFilterMs() (+12 more)

### Community 37 - ".Synthesize"
Cohesion: 0.13
Nodes (30): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), fixtureWAV() (+22 more)

### Community 38 - ".disableMic"
Cohesion: 0.21
Nodes (19): fakeEchoFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious(), constantSamples() (+11 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.08
Nodes (12): fakeAudioOutput, fakePlaybackStream, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream(), isDeviceError(), flattenPlaybackWrites() (+4 more)

### Community 40 - "e2eSink"
Cohesion: 0.14
Nodes (6): blockingSink, panicOnceSink, VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 41 - "NewSegmenter"
Cohesion: 0.14
Nodes (21): ProcessResult, Segment, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), finite() (+13 more)

### Community 42 - "go_pkg_time"
Cohesion: 0.13
Nodes (25): findAnswer(), buildRequestBody(), toMessageDTO(), toToolDTO(), parseContextWindow(), newStreamError(), parseStreamError(), scalarString() (+17 more)

### Community 43 - "ProfileForm.tsx"
Cohesion: 0.09
Nodes (42): ConfirmDelete, EditingState, onConfirmDelete(), renderProfile(), PROFILE_GROUPS, profileFormKey(), SecretBadge(), PROFILE_TYPES (+34 more)

### Community 44 - "New"
Cohesion: 0.07
Nodes (38): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), normalizeLanguage(), resolveLanguage(), captureSTTRequest() (+30 more)

### Community 45 - "Resample"
Cohesion: 0.13
Nodes (22): estimateFrequency(), sine(), toneAmplitude(), NewResampler(), Resample(), scaleEstimate(), ExampleResample(), TestNewResamplerHugeRates() (+14 more)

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
Cohesion: 0.17
Nodes (9): captureFramer, capturePipeline, openedCapture, Frame, Resampler, newCaptureFramer(), segmentLevel(), TestSegmentLevel() (+1 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.11
Nodes (8): fakeAudioInput, fakeCaptureStream, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, CaptureInfo, CaptureRequest

### Community 51 - "VoiceActivityDetector"
Cohesion: 0.14
Nodes (5): fakeVAD, e2eVAD, EchoCanceller, EchoOptions, VoiceActivityDetector

### Community 52 - "NewConversationID"
Cohesion: 0.12
Nodes (22): dialogueAdapter, mapDialogueError(), newDialogueMemStore(), newTestDialogueAdapter(), TestDialogueAdapter(), NewConversationID(), NewMessageID(), ParseConversationID() (+14 more)

### Community 53 - "frameQueue"
Cohesion: 0.20
Nodes (8): captureDataProc(), TestCaptureDataProcNoAllocs(), TestCaptureDataProcUsesNegotiatedFormat(), TestFrameQueueDropsOnOverflow(), newFrameQueue(), captureSource, frameQueue, playbackSource

### Community 54 - "log/slog.Logger"
Cohesion: 0.12
Nodes (21): NewDecisionModel(), TestNewDecisionModelInvalidProfile(), config, config, NewTranscriber(), WithLogger(), NewSynthesizer(), WithLogger() (+13 more)

### Community 55 - "GenerationParams"
Cohesion: 0.06
Nodes (52): AppTool, createConversationTool, fakeTool, memTool, overlayRegistry, requestBudget, toolRegistry, ToolResult (+44 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.10
Nodes (13): newClipStream(), fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, e2eSynthesizer, RequestError(), TestRequestError(), newFakeTTSFactory() (+5 more)

### Community 57 - "db_test.go"
Cohesion: 0.20
Nodes (19): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+11 more)

### Community 58 - "SettingsService"
Cohesion: 0.12
Nodes (13): TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles(), TestSettingsServiceUpdateDefaultModel(), TestSettingsServiceUpdateDefaultModelError(), TestSettingsServiceUpdateDefaultModelMapsParamsToPatch(), TestSettingsServiceUpdateVoiceSettings() (+5 more)

### Community 59 - "time.Time"
Cohesion: 0.27
Nodes (5): VoiceSession, VoiceState, fixedClock(), TestVoiceSessionInvalidTransitionMessage(), TestVoiceSessionTransitionMatrix()

### Community 60 - "conversation_repository_test.go"
Cohesion: 0.31
Nodes (22): NewConversationRepository(), assertConversationStored(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage() (+14 more)

### Community 61 - "profilesStore.ts"
Cohesion: 0.16
Nodes (15): MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions, ProfileFormProps, EngineProfile (+7 more)

### Community 62 - "SettingsServiceModule"
Cohesion: 0.11
Nodes (5): Settings, UpdateDefaultModelArgs, SettingsServiceModule, PendingUpdates, SettingsState

### Community 63 - "requireORT"
Cohesion: 0.13
Nodes (21): NewFactory(), cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames() (+13 more)

### Community 64 - "ModelProfile"
Cohesion: 0.27
Nodes (6): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, ProfileProvider

### Community 65 - "config/config.go"
Cohesion: 0.16
Nodes (11): Config, scalarConfig, staticProvider, newSecretStore(), ConfigFilePath(), DefaultConfigDir(), EnvFilePath(), Load() (+3 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.13
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.16
Nodes (13): newSSEStream(), newPCMStream(), blockingBody, IdleTimeoutReader, NewIdleTimeoutReader(), newBlockingBody(), TestIdleTimeoutReaderActiveReadsResetTimer(), TestIdleTimeoutReaderCloseStopsTimerAndUnblocksRead() (+5 more)

### Community 68 - "AudioChunk"
Cohesion: 0.25
Nodes (5): decodePCM16Mono(), pcmBytesToSamples(), fakeClipStream, streamRecvResult, AudioChunk

### Community 69 - "align_test.go"
Cohesion: 0.40
Nodes (17): newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband(), TestAlignerIgnoresUncorrelatedInput() (+9 more)

### Community 70 - "net/http.Response"
Cohesion: 0.11
Nodes (19): mapBadRequestError(), mapStatusError(), rejectsTools(), headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError() (+11 more)

### Community 72 - "Conversation"
Cohesion: 0.11
Nodes (17): getConversation(), syncMessages(), upsertConversation(), memStore, dialogueMemStore, Conversation, cloneDialogueConversation(), copyConversation() (+9 more)

### Community 73 - "monitor_test.go"
Cohesion: 0.16
Nodes (22): TestNewServiceRejectsNonPositiveMicLevelInterval(), monitorSamples(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelFromSamples(), TestMicLevelIntervalDefault(), TestMicLevelsBypassEventBufferAndSpool(), TestMicLevelSmooth() (+14 more)

### Community 74 - "captureEchoStage"
Cohesion: 0.10
Nodes (19): captureEchoStage, fakeEchoCanceller, playbackReference, ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing() (+11 more)

### Community 75 - "logging_test.go"
Cohesion: 0.09
Nodes (25): capturedLogRecord, captureLogHandler, New(), NewWithFile(), openRotatingWriter(), parseLevel(), captureStderr(), logAllLevels() (+17 more)

### Community 76 - "align.go"
Cohesion: 0.17
Nodes (14): absInt(), defaultAlignConfig(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration(), scratchBuffer() (+6 more)

### Community 77 - "Store"
Cohesion: 0.17
Nodes (14): engineSecretResolver, LoadDotEnv(), NewStore(), keyringOrNil(), newTestStore(), TestLoadDotEnv(), TestStoreDelete(), TestStoreKeyringAvailable() (+6 more)

### Community 78 - ".Push"
Cohesion: 0.24
Nodes (7): newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), EventRecord, EventSpool

### Community 79 - "EventSink"
Cohesion: 0.13
Nodes (10): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction() (+2 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 81 - "go_pkg_fmt"
Cohesion: 0.12
Nodes (3): SecretResolver, credentialW, fileOptions

### Community 82 - "NewVoiceService"
Cohesion: 0.15
Nodes (10): NewVoiceService(), boolText(), floatText(), TestVoiceServiceDisableMic(), TestVoiceServiceEnableMic(), TestVoiceServiceGetAudioDevices(), TestVoiceServiceGetVoiceStatus(), TestVoiceServiceMicMonitor() (+2 more)

### Community 83 - "fakeDialogue"
Cohesion: 0.06
Nodes (19): controlledDialogueReply, controlledReplyStream, countingDialogueStream, dialogueRequest, fakeConversation, fakeDialogue, fakeReplyStream, replyOrErr (+11 more)

### Community 84 - "eventBuffer"
Cohesion: 0.26
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "DialogueStream"
Cohesion: 0.19
Nodes (7): hookDialogue, e2eDialogue, formatConversationContext(), drainReplyStream(), Dialogue, DialogueMessage, DialogueStream

### Community 87 - "sentence.go"
Cohesion: 0.22
Nodes (15): SentenceSplitter, SentenceSplitterConfig, cloneRunes(), DefaultSentenceSplitterConfig(), firstBoundary(), isClosingRune(), isTerminator(), NewSentenceSplitter() (+7 more)

### Community 88 - "speexdsp_cgo_test.go"
Cohesion: 0.35
Nodes (15): benchmarkSignal(), erleDB(), rms(), rmsDB(), runCanceller(), msToSamples(), echoOptions(), TestCalibrationStall() (+7 more)

### Community 89 - "testSignal"
Cohesion: 0.36
Nodes (8): Framer, NewFramer(), TestFramerAppendsToDestination(), TestFramerFlush(), TestFramerReset(), TestFramerWrite(), testSignal(), TestResampleRateBounds()

### Community 90 - "voice_session_test.go"
Cohesion: 0.20
Nodes (27): outcome, arbitratingSession(), bargeInCapturingSession(), bargeInTranscribingSession(), capturingSession(), eventNames(), listeningSession(), newSession() (+19 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "context.CancelFunc"
Cohesion: 0.13
Nodes (7): enableState, micMonitorMode, micMonitorRun, micMonitorState, microphoneUnavailable(), micLevelSmooth(), CaptureStream

### Community 93 - "config/config_test.go"
Cohesion: 0.29
Nodes (14): load(), TestDefaultDBPath(), TestLoadBrokenJSON(), TestLoadEnvFileOverrides(), TestLoadEnvFileUnknownKeysIgnored(), TestLoadEnvOnly(), TestLoadEnvOverrides(), TestLoadJSONBeatenByEnvFile() (+6 more)

### Community 94 - "materializeEmbeddedModel"
Cohesion: 0.25
Nodes (11): TestMaterializeEmbeddedModelCacheWriteFailure(), TestMaterializeEmbeddedModelConcurrent(), TestResolveModelPathFallsBackToEmbeddedCopy(), TestVerifyModelBytesRejectsMismatch(), cacheModelDir(), findModelUp(), materializeEmbeddedModel(), replaceModelFile() (+3 more)

### Community 95 - "newTestCaptureStream"
Cohesion: 0.29
Nodes (11): captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames(), TestCaptureStreamFramePoolIsBoundedAndRecycles(), TestCaptureStreamQueueCapacityIsEight(), TestCaptureStreamReadAfterCloseIgnoresBufferedFrames() (+3 more)

### Community 96 - "sync.Mutex"
Cohesion: 0.16
Nodes (9): fakeChatModel, requestLog, dialogueChatFactory, dialogueChatModel, ChatRequest, ChatStream, fakeEmitter, panicOnceEmitter (+1 more)

### Community 97 - "sequenceSink"
Cohesion: 0.15
Nodes (3): countingSink, sequenceSink, VoiceReplyDeltaEvent

### Community 98 - "ReplyEvent"
Cohesion: 0.21
Nodes (6): ReplyEvent, ReplyEventKind, replyStream, newReplyStream(), scriptedReplyStream, signalingReplyStream

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.29
Nodes (7): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), playbackStream

### Community 101 - ".Get"
Cohesion: 0.23
Nodes (9): mapReadError(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef(), validateValue() (+1 more)

### Community 102 - "findRepoFile"
Cohesion: 0.21
Nodes (11): callerFile(), findRepoFile(), findRuntimeLibrary(), findUpFrom(), TestEnvironmentCloseIsIdempotent(), TestEnvironmentInitializeIsIdempotent(), TestMain(), TestModelFileChecksum() (+3 more)

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.20
Nodes (15): containsFloat(), itoa(), newCountingDialogueStream(), TestInitialVolumeAndLiveSetVolume(), TestPhraseQueueBackpressure(), Option, TestNewServiceValidation(), WithArbiterTimeout() (+7 more)

### Community 104 - "gatedSink"
Cohesion: 0.27
Nodes (3): gatedSink, newGatedSink(), TestRunEventsFinalDrainIncludesSpill()

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "fakePreferences"
Cohesion: 0.10
Nodes (8): suppressionFor(), TestSuppressionMapping(), echoCancellerSnapshot, fakePreferences, newFakePreferences(), NoiseSuppression, Canceller, suppressionSettings

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 109 - ".Emit"
Cohesion: 0.33
Nodes (6): VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "resolveLibraryPath"
Cohesion: 0.39
Nodes (8): setExecutablePath(), TestResolveRuntimeLibraryErrors(), TestResolveRuntimeLibraryFromExecutableDirectory(), TestResolveRuntimeLibraryIgnoresWorkingDirectory(), TestResolveRuntimeLibraryUsesArgumentAndEnvironment(), defaultLibraryName(), existingFile(), resolveLibraryPath()

### Community 114 - "TestAECEndToEndWithRealAdapter"
Cohesion: 0.36
Nodes (5): e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter()

### Community 115 - ".TranscriptReady"
Cohesion: 0.20
Nodes (10): sttResult, SpeechSegment, Transcript, NewSpeechSegment(), NewTranscript(), TestNewSpeechSegment(), TestNewTranscript(), TestVoiceSessionEventPayloads() (+2 more)

### Community 116 - ".golangci.yml"
Cohesion: 0.20
Nodes (9): formatters, enable, issues, max-issues-per-linter, max-same-issues, run, tests, timeout (+1 more)

### Community 117 - "task"
Cohesion: 0.25
Nodes (8): cmds, cmds, summary, task, cmds, summary, build:docker, install:msix:tools

### Community 118 - "shutdown.go"
Cohesion: 0.20
Nodes (4): appEmitter, shutdownWatcher, TestWatchContext(), watchContext()

### Community 119 - ".ContextWindowTokens"
Cohesion: 0.27
Nodes (3): budgetTestModel, windowedChatModel, windowDecisionModel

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

### Community 144 - "audio-purity"
Cohesion: 0.67
Nodes (3): deny, files, audio-purity

### Community 145 - "settings-app-boundaries"
Cohesion: 0.67
Nodes (3): settings-app-boundaries, deny, files

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 468 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **12 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Service` connect `Service` to `buildModel`, `EngineType`, `unavailableVoiceBackend`, `aec_e2e_test.go`, `context.Context`, `go_pkg_context`, `newVoiceBackend`, `voice/domain/events.go`, `fakePlaybackStream`, `capturePipeline`, `frameQueue`, `log/slog.Logger`, `SynthesizeRequest`, `time.Time`, `captureEchoStage`, `eventBuffer`, `DialogueStream`, `context.CancelFunc`, `sync.Mutex`, `gatedSink`, `.TranscriptReady`, `AudioDevices`?**
  _High betweenness centrality (0.043) - this node is a cross-community bridge._
- **Are the 101 inferred relationships involving `newTestEnv()` (e.g. with `TestCaptureBufferDropsFramesAndCountsLoss()` and `TestCaptureResampleAndDownmix()`) actually correct?**
  _`newTestEnv()` has 101 INFERRED edges - model-reasoned connections that need verification._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.06491398896462187 - nodes in this community are weakly interconnected._
- **Why does `testEnv` connect `testEnv` to `buildModel`, `aec_e2e_test.go`, `newTestEnv`, `.waitFor`, `testing.T`, `newVoiceBackend`, `.Get`, `.disableMic`, `fakePlaybackStream`, `New`, `fakeCaptureStream`, `SynthesizeRequest`, `recordingSink`, `monitor_test.go`, `EventSink`, `fakeDialogue`, `DialogueStream`, `fakePreferences`, `AudioDevices`, `fakeVADFactory`?**
  _High betweenness centrality (0.013) - this node is a cross-community bridge._
- **Should `voice_test.go` be split into smaller, more focused modules?**
  _Cohesion score 0.0988253319713994 - nodes in this community are weakly interconnected._
- **Why does `eventBuffer` connect `eventBuffer` to `Service`, `go_pkg_context`, `log/slog.Logger`, `EventSink`, `context.CancelFunc`, `sync.Mutex`?**
  _High betweenness centrality (0.010) - this node is a cross-community bridge._