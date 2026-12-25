# Graph Report - Lily  (2026-12-26)

## Corpus Check
- 343 files · ~407,587 words
- Verdict: corpus is large enough that graph structure adds value.
- Unclassified: 6 file(s) not represented in the graph (top: (none) 4, .example 1, .onnx 1)

## Summary
- 5172 nodes · 20515 edges · 178 communities (159 shown, 19 thin omitted)
- Extraction: 80% EXTRACTED · 20% INFERRED · 0% AMBIGUOUS · INFERRED: 4145 edges (avg confidence: 0.83)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `db475182`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- SettingsScreen.tsx
- voice/ports/ports.go
- turnState
- ReplyStats
- ProfileID
- backend.ts
- encoding/json.RawMessage
- llm/openai/openai_test.go
- wailsBackend.ts
- Settings
- Store
- testing.T
- Run
- Dependencies
- MockBackend
- fakeSTTFactory
- adapter_test.go
- Service
- backend.ts
- newTestEnv
- .waitFor
- Profile
- ProfileCatalog
- ConversationID
- logging_test.go
- NewProfilesService
- go_pkg_time
- package.json
- go_pkg_github_com_stretchr_testify_require
- parseUIDTO
- config/config_test.go
- VoiceSessionID
- ChatChunk
- New
- secrets_test.go
- Backend
- speexdsp/config.go
- fakePreferences
- .disableMic
- fakePlaybackStream
- .Emit
- NewSegmenter
- journalFormat.ts
- collect
- New
- go_pkg_context
- with
- dto.go
- newSampleQueue
- Button
- fakeCaptureStream
- align_test.go
- NewConversationID
- New
- time.Duration
- DefaultGenerationParams
- SynthesizeRequest
- JournalStream
- captureEchoStage
- JournalApp.tsx
- newTestDB
- ChatRequest
- db_test.go
- detector_test.go
- SpeechUsageEntry
- model_test.go
- .OpenCapture
- sync.Once
- AudioChunk
- MessageCost
- net/http.Response
- recordingSink
- Service
- GenerationParams
- ReferenceRing
- config/config.go
- setupWithOptions
- align.go
- EventSink
- EventSink
- compilerOptions
- .Get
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
- setupWindowed
- testEnv
- journalAdapter
- voice_session_test.go
- speexdsp_cgo_test.go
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
- testStore
- ChatRequest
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
- StatsResizeHandle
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
- NewTranscript
- newTestCaptureStream
- .loadTail
- ToolDefinition
- DialogueSummary
- JournalBounds
- .executeTool
- AppTool
- VoiceReplyCancelledEvent
- Record
- VoiceReplyDoneEvent
- domain/usage_test.go
- blockingSink
- VoiceReplyFailedEvent
- .AttachMainWindow
- sync.Mutex
- .SpeechEnded
- ChatMessage
- toolCallAccumulator
- usage-boundaries
- voice-boundaries
- .InterruptionDecided
- useJournalStream
- SettingsUpdated
- DialogueUsage
- zeroReader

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

## Communities (178 total, 19 thin omitted)

### Community 0 - "SettingsScreen.tsx"
Cohesion: 0.05
Nodes (72): Card(), CardAction(), CardContent(), CardDescription(), CardHeader(), CardTitle(), Collapsible(), CollapsibleContent() (+64 more)

### Community 1 - "voice/ports/ports.go"
Cohesion: 0.17
Nodes (15): paramsFromDomain(), TestValidateSTTProfile(), validSTTProfile(), ValidateSTTProfile(), TestValidateProfile(), validOmnivoiceProfile(), Capabilities, SecretResolver (+7 more)

### Community 2 - "turnState"
Cohesion: 0.14
Nodes (11): ensurePlaybackResult, playbackRun, turnFailure, turnState, errorText(), isDeviceError(), replyFailureText(), validatePlaybackInfo() (+3 more)

### Community 3 - "ReplyStats"
Cohesion: 0.07
Nodes (41): getConversation(), parseRole(), parseStatus(), restoreMessage(), boolToInt(), buildMessageStatsRow(), decodeStatsSteps(), encodeStatsSteps() (+33 more)

### Community 4 - "ProfileID"
Cohesion: 0.15
Nodes (15): withContextError(), fakeChatFactory, fakeProfiles, memFactory, e2eTTSFactory, engineCatalog, fakeDecisionFactory, ProfileID (+7 more)

### Community 5 - "backend.ts"
Cohesion: 0.04
Nodes (55): ADR-0006, zustand@^5.1.1, MessageBubble(), TypingDots(), collectSoundTags(), escapeRegExp(), hideSoundTags(), HideSoundTagsOptions (+47 more)

### Community 6 - "encoding/json.RawMessage"
Cohesion: 0.07
Nodes (38): floatPtr(), paramSpecs(), parseContextWindow(), parseStreamError(), scalarString(), Params, parseParams(), paramSpecs() (+30 more)

### Community 7 - "llm/openai/openai_test.go"
Cohesion: 0.17
Nodes (40): Config, New(), sampleRequest(), sseHandler(), TestCloseIdempotent(), testConfig(), TestContextWindowTokensFromConfig(), TestNewChatModelFactory() (+32 more)

### Community 8 - "wailsBackend.ts"
Cohesion: 0.03
Nodes (73): InterruptionDecision, JournalSinceRequest, JournalTailRequest, booleanOr(), chatServiceModules, ConversationCreatedPayload, createWailsBackend(), emptyOverallUsage() (+65 more)

### Community 9 - "Settings"
Cohesion: 0.09
Nodes (35): sampleSettings(), TestStoreSaveOverwrites(), Settings, cleanupMissingReferences(), storedSettings(), TestServiceDeleteProfileInUse(), TestServiceLoadCleansMissingReferences(), TestServiceLoadCleanupPreservesRetortPrompt() (+27 more)

### Community 10 - "Store"
Cohesion: 0.16
Nodes (16): newBackend(), newBackend(), engineSecretResolver, newSecretStore(), NewStore(), keyringOrNil(), newTestStore(), TestStoreDelete() (+8 more)

### Community 11 - "testing.T"
Cohesion: 0.05
Nodes (65): TestDefaultPrompts(), testProfileStore(), TestProfileStoreLoadInvalidFiles(), TestProfileStoreLoadMissingFile(), TestProfileStoreLoadNormalizesParams(), TestProfileStoreLoadNullProfiles(), TestProfileStoreLoadsLegacySecretRefAndDropsItOnSave(), TestProfileStoreRoundTrip() (+57 more)

### Community 12 - "Run"
Cohesion: 0.09
Nodes (33): LLMDescriptor(), TestDescriptor(), TestLLMDescriptorSchema(), TestTTSDescriptor(), TTSDescriptor(), TestTTSDescriptorSchema(), main(), EngineID (+25 more)

### Community 13 - "Dependencies"
Cohesion: 0.06
Nodes (29): Dependencies, fakeAudioDevices, VoiceStatus, unavailableVoiceBackend, voiceCloser, voiceDependencies, clampVolume(), newUnavailableVoiceBackend() (+21 more)

### Community 14 - "MockBackend"
Cohesion: 0.03
Nodes (59): ProfileFormProps, Conversation, CostSummary, EngineProfile, JournalBatch, JournalTail, ModelRef, ProfileInput (+51 more)

### Community 15 - "fakeSTTFactory"
Cohesion: 0.17
Nodes (7): fakeSTTFactory, e2eSTTFactory, e2eTranscriber, newFakeSTTFactory(), AudioSegment, TranscribeRequest, Transcript

### Community 16 - "adapter_test.go"
Cohesion: 0.29
Nodes (3): TestPlaybackSourceFillNoAllocs(), countingReference, recordingReference

### Community 17 - "Service"
Cohesion: 0.08
Nodes (11): captureAttempt, micMonitorMode, micMonitorRun, micMonitorState, sttResult, microphoneUnavailable(), segmentLevel(), TestSegmentLevel() (+3 more)

### Community 18 - "backend.ts"
Cohesion: 0.14
Nodes (30): PROFILE_TYPES, ProfileForm(), clearFeedback(), onEngineChange(), onParamChange(), onSubmit(), onTypeChange(), SecretSection() (+22 more)

### Community 19 - "newTestEnv"
Cohesion: 0.09
Nodes (50): TestCaptureBufferDropsFramesAndCountsLoss(), TestCaptureResampleAndDownmix(), TestInitialVolumeAndLiveSetVolume(), TestRepeatedCyclesNoGoroutineLeak(), TestVolumeWhileUnavailableAndStopIdempotent(), TestPlaybackReferenceNilWithoutAEC(), TestBargeInFalseDropsFramesDuringSpeaking(), TestBargeInPreferredErrorKeepsLastValue() (+42 more)

### Community 20 - ".waitFor"
Cohesion: 0.21
Nodes (47): fakeMessage, transcriptScript, TestConversationCreatedSwitchesTarget(), TestStopTearsDownActiveTurn(), TestSwitchConversationWhileReplyActive(), TestTTSVoiceMapping(), startSpeakingTurn(), TestBargeInNoSpeechKeepsReply() (+39 more)

### Community 21 - "Profile"
Cohesion: 0.07
Nodes (21): TestValidateLLMProfile(), validLLMProfile(), ValidateLLMProfile(), TestValidateTTSProfile(), validTTSProfile(), ValidateTTSProfile(), fakeEngineCatalog, ProfileInUseError (+13 more)

### Community 22 - "ProfileCatalog"
Cohesion: 0.15
Nodes (23): NewProfileStore(), sampleCatalog(), TestProfileStoreSaveCreatesDirectory(), TestProfileStoreSaveFailureLeavesNoTempAndKeepsPath(), EngineProfile, ProfileCatalog, pricedCatalog(), baseBootstrapCatalog() (+15 more)

### Community 23 - "ConversationID"
Cohesion: 0.15
Nodes (21): syncMessages(), assertConversationStored(), upsertConversation(), syncMessageStats(), memStore, Conversation, cloneDialogueConversation(), copyConversation() (+13 more)

### Community 24 - "logging_test.go"
Cohesion: 0.07
Nodes (37): capturedLogRecord, captureLogHandler, CanonicalLevel(), canonicalSlogLevel(), New(), newLevel(), NewWithFile(), openRotatingWriter() (+29 more)

### Community 25 - "NewProfilesService"
Cohesion: 0.13
Nodes (19): degradedSecretStatus(), NewProfilesService(), profileFromInput(), floatPtr(), newFakeProfilesBackend(), TestProfilesServiceCreateProfile(), TestProfilesServiceCreateProfileErrors(), TestProfilesServiceCreateProfileKeylessDerivedStatus() (+11 more)

### Community 26 - "go_pkg_time"
Cohesion: 0.15
Nodes (17): normalizeLanguage(), resolveLanguage(), hookDialogue, MicLevelSink, TestFramerConstants(), TestArbiterDefaultPromptsAvailable(), containsFloat(), testPlaybackClip() (+9 more)

### Community 27 - "package.json"
Cohesion: 0.06
Nodes (41): devDependencies, eslint@^10.17.0, @eslint/js@^10.0.1, eslint-plugin-react-hooks@^7.1.1, eslint-plugin-react-refresh@^0.5.8, globals@^17.15.1, tailwindcss@^4.3.5, @tailwindcss/vite@^4.3.5 (+33 more)

### Community 28 - "go_pkg_github_com_stretchr_testify_require"
Cohesion: 0.08
Nodes (44): derefInt(), findAnswer(), hasDecisionUsageFields(), maxInt(), parseDecisionUsage(), buildRequestBody(), hasRejectionPhrase(), mapBadRequestError() (+36 more)

### Community 29 - "parseUIDTO"
Cohesion: 0.17
Nodes (13): decodeVoiceEvent(), encodeVoiceEvent(), voiceEventKind(), collectJSONStructFields(), collectStringConsts(), jsonFieldsOf(), parseUIDTO(), removeString() (+5 more)

### Community 30 - "config/config_test.go"
Cohesion: 0.15
Nodes (24): writeFileAtomic(), load(), normalizeLoadedLogLevel(), TestDefaultDBPath(), TestLoadBrokenJSON(), TestLoadEnvFileOverrides(), TestLoadEnvFileUnknownKeysIgnored(), TestLoadEnvOnly() (+16 more)

### Community 31 - "VoiceSessionID"
Cohesion: 0.06
Nodes (27): BargeInDetected, InterruptionDecided, MicDisabled, MicEnabled, NoSpeechDetected, PendingTurnStarted, ReplyFailed, SpeakingFailed (+19 more)

### Community 32 - "ChatChunk"
Cohesion: 0.06
Nodes (15): mapFinishReason(), parseChunk(), blockingStream, cancelThenEOFStream, ignoreCancelStream, memStream, releaseStream, scriptedStream (+7 more)

### Community 33 - "New"
Cohesion: 0.08
Nodes (64): acceptForFormat(), buildRequestBody(), TestTimeoutConfiguration(), New(), NewSynthesizer(), normalizeLanguage(), normalizeParams(), parseParams() (+56 more)

### Community 34 - "secrets_test.go"
Cohesion: 0.16
Nodes (12): mapReadError(), targetName(), TestMapReadError(), TestTargetName(), TestValidateRef(), TestValidateValue(), validateRef(), validateValue() (+4 more)

### Community 36 - "speexdsp/config.go"
Cohesion: 0.17
Nodes (21): defaultConfig(), NewFactory(), TestFactoryConfigValidation(), TestFactoryDefaults(), TestNewRequestValidation(), WithDenoise(), WithEchoSuppress(), WithFilterMs() (+13 more)

### Community 37 - "fakePreferences"
Cohesion: 0.10
Nodes (7): suppressionFor(), TestSuppressionMapping(), fakePreferences, newFakePreferences(), NoiseSuppression, Canceller, suppressionSettings

### Community 38 - ".disableMic"
Cohesion: 0.16
Nodes (21): fakeEchoFactory, fakeVADFactory, newFakeEchoFactory(), TestAECInitialNoiseSuppressionPassedToFactory(), TestAECInitialNoiseSuppressionReadErrorUsesDefault(), TestAECLiveNoiseSuppressionAppliedOnChange(), TestAECNoiseSuppressionBypassedStageSafe(), TestAECNoiseSuppressionReadErrorKeepsPrevious() (+13 more)

### Community 39 - "fakePlaybackStream"
Cohesion: 0.08
Nodes (10): fakeAudioOutput, fakePlaybackStream, playbackReference, e2eAudioOutput, e2ePlaybackStream, newFakeAudioOutput(), newFakePlaybackStream(), flattenPlaybackWrites() (+2 more)

### Community 40 - ".Emit"
Cohesion: 0.33
Nodes (6): VoiceMicLevelEvent, NewVoiceEventSink(), TestVoiceEventSinkEvents(), TestVoiceEventSinkNilEmitter(), EventEmitter, VoiceEventSink

### Community 41 - "NewSegmenter"
Cohesion: 0.14
Nodes (21): ProcessResult, Segment, Segmenter, SegmenterConfig, segmenterState, DefaultSegmenterConfig(), durationSamples(), finite() (+13 more)

### Community 42 - "journalFormat.ts"
Cohesion: 0.04
Nodes (92): Input(), isRecordingLevel(), isShowFilter(), JournalControls(), JournalControlsProps, copyTextToClipboard(), JournalDetail(), JournalDetailProps (+84 more)

### Community 43 - "collect"
Cohesion: 0.28
Nodes (24): ToolRegistry, newRequestsRecorder(), scriptedToolCallChunk(), TestSendMessageContextBudgetDirectiveEstimated(), TestSendMessageContextBudgetDropsTools(), TestSendMessageContextBudgetToolLoopTransientTail(), collect(), kinds() (+16 more)

### Community 44 - "New"
Cohesion: 0.13
Nodes (33): buildMultipart(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewTranscriber(), STTDescriptor(), captureSTTRequest() (+25 more)

### Community 45 - "go_pkg_context"
Cohesion: 0.21
Nodes (8): contextAwareStream, createConversationResult, ContextWindowReporter, conversationRow, messageUpsert, statsStepJSON, statsUsageJSON, summaryRow

### Community 46 - "with"
Cohesion: 0.06
Nodes (32): concurrency, cancel-in-progress, group, CC, CGO_ENABLED, LILY_ONNXRUNTIME_PATH, jobs, windows-cgo (+24 more)

### Community 47 - "dto.go"
Cohesion: 0.06
Nodes (38): AudioDevice, AudioDevices, ContextOccupancy, Conversation, ConversationCreatedPayload, ConversationSummary, CostBreakdown, CostSummary (+30 more)

### Community 48 - "newSampleQueue"
Cohesion: 0.19
Nodes (17): decodePlaybackF32(), TestPlaybackSourceTapBeforeQueueAndNilReference(), TestPlaybackSourceTapForwardsPostVolumeSamples(), TestSampleQueueCloseUnblocksWriterAndDrain(), TestSampleQueueReadAppliesVolumeAndZeroPads(), TestSampleQueueSteadyStateNoAllocs(), TestSampleQueueWaitEmptyAndContext(), TestSampleQueueWaitEmptyBroadcastsToAllWaiters() (+9 more)

### Community 49 - "Button"
Cohesion: 0.07
Nodes (43): App(), AppSidebar(), handleOpenJournal(), NAV_ITEMS, root, rootElement, ThemeToggle(), Button() (+35 more)

### Community 50 - "fakeCaptureStream"
Cohesion: 0.10
Nodes (11): fakeAudioInput, fakeCaptureStream, openedCapture, e2eAudioInput, e2eCaptureStream, newFakeCaptureStream(), AudioFrame, AudioInput (+3 more)

### Community 51 - "align_test.go"
Cohesion: 0.35
Nodes (21): defaultAlignConfig(), newAligner(), feedAligner(), testAlignConfig(), TestAlignerAccurateHintDoesNotRealign(), TestAlignerCalibratesAndRealignsOnLagChange(), TestAlignerCalibrationNoAllocs(), TestAlignerFirstCalibrationDeadband() (+13 more)

### Community 52 - "NewConversationID"
Cohesion: 0.08
Nodes (15): conversationLock, SendMessageCommand, SendUserMessagesCommand, dialogueMemStore, ConversationID, newDialogueMemStore(), newTestDialogueAdapter(), TestDialogueAdapter() (+7 more)

### Community 53 - "New"
Cohesion: 0.12
Nodes (31): buildRequestBody(), Config, Option, TestRequestTimeoutConfiguration(), New(), NewSynthesizer(), assertFixtureClip(), captureTTSRequest() (+23 more)

### Community 54 - "time.Duration"
Cohesion: 0.13
Nodes (22): config, Option, TestStreamTimeoutConfiguration(), NewChatModel(), WithHTTPClient(), WithLogger(), WithStreamIdleTimeout(), WithTimeout() (+14 more)

### Community 55 - "DefaultGenerationParams"
Cohesion: 0.25
Nodes (18): outputReserve(), planRequestBudget(), budgetAssistant(), budgetLogger(), budgetUser(), TestOutputReserve(), TestPlanRequestBudgetClampsMaxTokens(), TestPlanRequestBudgetCountsToolsAgainstHistory() (+10 more)

### Community 56 - "SynthesizeRequest"
Cohesion: 0.17
Nodes (7): fakeStreamingSynthesizer, fakeSynthesizer, fakeTTSFactory, newFakeTTSFactory(), AudioClip, AudioClipStream, SynthesizeRequest

### Community 58 - "captureEchoStage"
Cohesion: 0.16
Nodes (4): captureEchoStage, echoCancellerSnapshot, fakeEchoCanceller, EchoStats

### Community 59 - "JournalApp.tsx"
Cohesion: 0.08
Nodes (32): dependencies, class-variance-authority@^0.7.1, cn@^0.5.2, lucide-react@^1.96.0, radix-ui@^1.9.1, react@^19.3.1, react-dom@^19.3.1, recharts@^3.11.3 (+24 more)

### Community 60 - "newTestDB"
Cohesion: 0.26
Nodes (32): NewConversationRepository(), assertTimeMillis(), convID(), execSQL(), msgID(), mustConversation(), mustMessage(), streamingFixture() (+24 more)

### Community 61 - "ChatRequest"
Cohesion: 0.10
Nodes (9): TestContextWindowTokens(), budgetTestModel, memModel, plainBudgetModel, reportingModel, windowedChatModel, windowDecisionModel, DecisionModel (+1 more)

### Community 62 - "db_test.go"
Cohesion: 0.12
Nodes (30): dsn(), Open(), appliedRows(), appliedVersion(), indexCount(), queryCount(), rowCount(), tableCount() (+22 more)

### Community 63 - "detector_test.go"
Cohesion: 0.07
Nodes (24): NewFactory(), cancelledContext(), mustReadFile(), newDetector(), noiseFrames(), requireORT(), runFrames(), speechFrames() (+16 more)

### Community 64 - "SpeechUsageEntry"
Cohesion: 0.14
Nodes (15): blockingUsageRecorder, recordingVoiceUsage, usageAdapter, clonePricing(), newUsageAdapter(), usageOutcomeFromConversation(), usageOutcomeFromVoice(), Service (+7 more)

### Community 65 - "model_test.go"
Cohesion: 0.06
Nodes (78): contextWindow(), New(), baseConfig(), baseInput(), decideChoice(), newFixture(), TestDecideCloseErrorDoesNotOverrideSuccess(), TestDecideCustomInstructions() (+70 more)

### Community 66 - ".OpenCapture"
Cohesion: 0.14
Nodes (20): deviceConfig(), explicitDevice(), negotiatedPlaybackInfo(), New(), parseDeviceID(), playbackQueueCapacity(), resolveCaptureRequest(), resolvePlaybackRequest() (+12 more)

### Community 67 - "sync.Once"
Cohesion: 0.08
Nodes (18): newSSEStream(), newPCMStream(), blockingChatStream, enableState, fakeTranscriber, generation, blockingBody, IdleTimeoutReader (+10 more)

### Community 68 - "AudioChunk"
Cohesion: 0.17
Nodes (7): decodePCM16Mono(), newClipStream(), pcmBytesToSamples(), fakeClipStream, clipStream, streamRecvResult, AudioChunk

### Community 69 - "MessageCost"
Cohesion: 0.36
Nodes (5): CostBreakdown, MessageCost, allocateCostBreakdown(), recordCostBreakdown(), fakeCostBackend

### Community 70 - "net/http.Response"
Cohesion: 0.13
Nodes (14): headerTransport, mapStatusError(), headerTransport, mapStatusError(), mapStatusError(), headerTransport, errorReadLimit(), ErrorSnippet() (+6 more)

### Community 72 - "Service"
Cohesion: 0.07
Nodes (29): eventRecordingStore, recordedUsageCall, recordingUsageRecorder, roundResult, AssistantReplyCancelled, AssistantReplyCompleted, AssistantReplyFailed, AssistantReplyStarted (+21 more)

### Community 73 - "GenerationParams"
Cohesion: 0.15
Nodes (20): GenerationParams, TestGenerationParamsValidate(), withFrequency(), withMaxTokens(), withPresence(), withSeed(), withStop(), withTemperature() (+12 more)

### Community 74 - "ReferenceRing"
Cohesion: 0.21
Nodes (15): ReferenceReader, ReferenceRing, ReferenceRingStats, NewReferenceReader(), NewReferenceRing(), TestReferenceReaderResamplesAndDownmixes(), TestReferenceReaderSameRate(), TestReferenceReaderUnderrunIsSilence() (+7 more)

### Community 75 - "config/config.go"
Cohesion: 0.14
Nodes (13): Config, scalarConfig, staticProvider, ConfigFilePath(), DefaultConfigDir(), EnvFilePath(), envLogLevel(), Load() (+5 more)

### Community 76 - "setupWithOptions"
Cohesion: 0.36
Nodes (15): Option, setupWithOptions(), WithClock(), WithLogger(), WithUsageRecorder(), newTestClock(), terminalEvent(), TestSendMessageBudgetFailureHasNoStatsOrEntries() (+7 more)

### Community 77 - "align.go"
Cohesion: 0.20
Nodes (12): absInt(), estimateLag(), frameRMS(), newEstimateScratch(), newSampleHistory(), samplesToDuration(), scratchBuffer(), TestSampleHistoryCopyLast() (+4 more)

### Community 78 - "EventSink"
Cohesion: 0.13
Nodes (10): EventSink, fakeEventSpool, newEventBuffer(), deltaAt(), newQueueService(), TestEventQueueConcurrentEnqueueDrain(), TestEventQueueMemorySpillAndOverflow(), TestEventQueuePriorityEviction() (+2 more)

### Community 79 - "EventSink"
Cohesion: 0.21
Nodes (10): NewEventSpool(), newTestEventSpool(), TestEventSpoolClear(), TestEventSpoolConcurrentAccess(), TestEventSpoolEvictOldestNonPriority(), TestEventSpoolFIFOAndLen(), prepareVoiceEventSpool(), TestPrepareVoiceEventSpoolClearsLeftovers() (+2 more)

### Community 80 - "compilerOptions"
Cohesion: 0.10
Nodes (20): compilerOptions, allowImportingTsExtensions, baseUrl, isolatedModules, jsx, lib, module, moduleResolution (+12 more)

### Community 81 - ".Get"
Cohesion: 0.16
Nodes (7): New(), TestNonWindowsBackendUnavailable(), TestWindowsKeyringSmoke(), TestWindowsBackendValidatesBeforeWinAPI(), reachableKeyring, unavailableKeyring, fakeKeyring

### Community 82 - "NewJournalService"
Cohesion: 0.11
Nodes (14): NewJournalService(), normalizeJournalSource(), normalizeSinceBytes(), normalizeTailBytes(), normalizeTailLines(), TestJournalServiceGetJournalInfo(), TestJournalServiceOpenJournalLocation(), TestJournalServiceReadJournalSince() (+6 more)

### Community 83 - "frameQueue"
Cohesion: 0.23
Nodes (7): captureDataProc(), TestCaptureDataProcNoAllocs(), TestFrameQueueDropsOnOverflow(), newFrameQueue(), captureSource, frameQueue, playbackSource

### Community 84 - "eventBuffer"
Cohesion: 0.25
Nodes (3): eventBuffer, isPriorityEvent(), TestIsPriorityEvent()

### Community 85 - "fakeSettingsBackend"
Cohesion: 0.06
Nodes (18): DefaultModelPatch, GenerationParamsPatch, TestServiceProfileValidationForSettings(), TestServiceSelectAudioProfiles(), TestSettingsServiceGetSettings(), TestSettingsServiceGetSettingsDefaults(), TestSettingsServiceGetSettingsError(), TestSettingsServiceSelectProfiles() (+10 more)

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
Cohesion: 0.06
Nodes (105): ChartConfig, ChartContainer(), ChartContext, ChartContextProps, ChartLegendContent(), ChartStyle(), ChartTooltipContent(), getPayloadConfigFromPayload() (+97 more)

### Community 90 - "conversation/app/service_test.go"
Cohesion: 0.20
Nodes (26): createConversation(), fixedTestTime(), setup(), TestCancelGenerationUnknownConversation(), TestCancelGenerationViaClose(), TestCancelGenerationViaService(), TestConcurrentSendsAreSerialized(), TestDeleteConversation() (+18 more)

### Community 91 - "components.json"
Cohesion: 0.11
Nodes (17): aliases, components, hooks, lib, ui, utils, iconLibrary, rsc (+9 more)

### Community 92 - "setupWindowed"
Cohesion: 0.19
Nodes (16): newFakeStore(), compactProfile(), populateOldUnit(), setupWindowed(), TestSendMessageContextBudgetDropsOldUnits(), TestSendMessageContextBudgetFailsBeforeStream(), TestSendMessageContextBudgetSystemPromptTooLarge(), TestSendUserMessagesBatchKeptAsNewestUnit() (+8 more)

### Community 93 - "testEnv"
Cohesion: 0.15
Nodes (11): controlledReplyStream, testEnv, turnFailureKind, newControlledReplyStream(), runDeferredFailureCase(), TestDeferredFailureDuringBargeIn(), TestPlaybackFailureDuringBargeInDoesNotReopenPlayback(), TestReplyEventsBargeInYieldCancelledThenNewTurn() (+3 more)

### Community 94 - "journalAdapter"
Cohesion: 0.16
Nodes (12): journalAdapter, journalOpener, newJournalAdapter(), TestJournalAdapterGetJournalInfoWithoutReader(), TestJournalAdapterReadErrors(), fakeJournalBackend, JournalBatch, JournalInfo (+4 more)

### Community 95 - "voice_session_test.go"
Cohesion: 0.19
Nodes (27): arbitratingSession(), bargeInCapturingSession(), bargeInTranscribingSession(), capturingSession(), eventNames(), listeningSession(), newSession(), speakingSession() (+19 more)

### Community 96 - "speexdsp_cgo_test.go"
Cohesion: 0.31
Nodes (14): benchmarkSignal(), erleDB(), rms(), rmsDB(), runCanceller(), echoOptions(), TestCalibrationStall(), TestCancellerEchoSuppression() (+6 more)

### Community 98 - "ReplyEvent"
Cohesion: 0.15
Nodes (12): ReplyEvent, ReplyEventKind, dialogueStream, mapDialogueEventKind(), TestMapDialogueEventKind(), sendAndCollectAsync(), TestReplyStreamCancelWhileEmitBlocked(), TestReplyStreamCloseDropsNonTerminalWhenFull() (+4 more)

### Community 99 - "updates"
Cohesion: 0.13
Nodes (14): prefix, patterns, patterns, github-actions, go-modules, interval, updates, commit-message (+6 more)

### Community 100 - "playbackStream"
Cohesion: 0.27
Nodes (8): newTestPlaybackStream(), TestPlaybackStreamCloseIsIdempotent(), TestPlaybackStreamDrainContext(), TestPlaybackStreamInfo(), TestPlaybackStreamSetVolumeValidation(), TestPlaybackStreamWriteAndDrain(), captureStream, playbackStream

### Community 101 - "newTestService"
Cohesion: 0.07
Nodes (36): memProfile, staticProfileProvider, dialogueProfiles, settingsProfileProvider, ModelProfile, newUsageAdapterFixture(), TestUsageAdapterMappingErrorsAndRepoFailure(), TestUsageAdapterSpeechAndDecision() (+28 more)

### Community 102 - "DialogueStream"
Cohesion: 0.15
Nodes (8): e2eDialogue, e2eVADFactory, e2eSpeechLike(), e2eWhiteNoise(), newE2EVADFactory(), TestAECEndToEndWithRealAdapter(), drainReplyStream(), DialogueStream

### Community 103 - "TestPhraseQueueBackpressure"
Cohesion: 0.21
Nodes (15): itoa(), newCountingDialogueStream(), TestPhraseQueueBackpressure(), TestNewServiceRejectsNonPositiveMicLevelInterval(), Option, NewService(), TestNewServiceValidation(), WithArbiterTimeout() (+7 more)

### Community 105 - "build.sh"
Cohesion: 0.33
Nodes (11): CGO_ENABLED, die(), find_wails3(), is_windows(), log(), require_command(), build.sh script, to_native_path() (+3 more)

### Community 106 - "capturePipeline"
Cohesion: 0.08
Nodes (40): captureFramer, capturePipeline, Frame, Framer, PlaybackConverter, Resampler, NewFramer(), TestFramerAppendsToDestination() (+32 more)

### Community 107 - "listDevices"
Cohesion: 0.28
Nodes (6): deviceInfoToPort(), deviceKindName(), listDevices(), TestDeviceInfoToPort(), TestDeviceKindName(), AudioDevice

### Community 108 - "journalStream.ts"
Cohesion: 0.13
Nodes (13): formatClockTime(), JOURNAL_BACKFILL_CHUNK_BYTES, JOURNAL_LIVE_CHUNK_BYTES, JOURNAL_PARSE_SLICE_LINES, JOURNAL_PAUSE_MAX_BYTES, JOURNAL_POLL_INTERVAL_MS, JOURNAL_POLL_MAX_BACKOFF_MS, JOURNAL_SNAPSHOT_POLL_INTERVAL_MS (+5 more)

### Community 109 - "e2eSink"
Cohesion: 0.24
Nodes (4): VoiceInterruptionEvent, VoiceStateEvent, VoiceTranscriptEvent, e2eSink

### Community 110 - "VoiceSession"
Cohesion: 0.22
Nodes (6): VoiceSession, VoiceState, wallMs(), fixedClock(), TestVoiceSessionInvalidTransitionMessage(), TestVoiceSessionTransitionMatrix()

### Community 111 - "vars"
Cohesion: 0.22
Nodes (8): vars, APP_NAME, BIN_DIR, GOOS, ONNXRUNTIME_VERSION, PACKAGE_MANAGER, VITE_PORT, version

### Community 112 - "tasks"
Cohesion: 0.22
Nodes (9): summary, cmds, summary, cmds, summary, tasks, build, dev (+1 more)

### Community 113 - "NewConversationID"
Cohesion: 0.11
Nodes (27): dialogueAdapter, mapDialogueError(), NewConversationID(), NewMessageID(), ParseConversationID(), TestNewIDs(), errorText(), NewChatService() (+19 more)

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

### Community 118 - "testStore"
Cohesion: 0.15
Nodes (14): New(), testStore(), TestStoreLoadExplicitNoiseSuppressionFalseZeroKept(), TestStoreLoadInvalidJSON(), TestStoreLoadInvalidSettings(), TestStoreLoadInvalidVoiceFields(), TestStoreLoadLegacyFileDefaults(), TestStoreLoadLegacyFileZeroParamsMaterializesDefaults() (+6 more)

### Community 119 - "ChatRequest"
Cohesion: 0.30
Nodes (5): fakeChatModel, requestLog, TestSendMessageContextBudgetClampsMaxTokens(), ChatRequest, ChatStream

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
Cohesion: 0.08
Nodes (33): Clip, wavChunk, wavSpec, Downmix(), downmix(), TestDownmix(), TestDownmixCopiesMono(), TestUpmix() (+25 more)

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

### Community 134 - "wailsJournalHost"
Cohesion: 0.26
Nodes (4): appEmitter, fakeJournalScreens, journalWorkArea, wailsJournalHost

### Community 135 - "go_pkg_fmt"
Cohesion: 0.11
Nodes (6): isSlogAttrConstructor(), reservedKeyViolations(), slogImportNames(), TestNoReservedSlogAttrKeys(), fileOptions, VoiceActivityDetectorFactory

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
Nodes (35): writeFileAtomic(), staticSecrets, fakeProfileStore, fakeSecretStore, testService, e2ePrefs, fakeProfileStore, fakeSecretStore (+27 more)

### Community 147 - "Kind"
Cohesion: 0.22
Nodes (10): Kind, UsageKind, usageKindFromConversation(), Option, NewService(), floatPtr(), TestServiceRecord(), TestServiceRecordValidationAndRepoError() (+2 more)

### Community 148 - "monitor_test.go"
Cohesion: 0.18
Nodes (20): defaultSamples(), monitorSamples(), startMonitorEnv(), TestCaptureReadErrorWithActiveTapMonitor(), TestMicLevelFromSamples(), TestMicLevelsBypassEventBufferAndSpool(), TestMicLevelSmooth(), TestMicMonitorEnableDisableTransitions() (+12 more)

### Community 149 - "NewTranscript"
Cohesion: 0.67
Nodes (3): Transcript, NewTranscript(), TestNewTranscript()

### Community 150 - "newTestCaptureStream"
Cohesion: 0.34
Nodes (11): captureFrameCapacity(), captureFrameSlots(), newTestCaptureStream(), TestCaptureDataProcUsesNegotiatedFormat(), TestCaptureFrameSlotsClamped(), TestCaptureStreamCloseRecyclesBufferedFrames(), TestCaptureStreamFramePoolIsBoundedAndRecycles(), TestCaptureStreamQueueCapacityIsEight() (+3 more)

### Community 151 - ".loadTail"
Cohesion: 0.29
Nodes (5): ParsedJournalLine, JournalLineItem, planTailLoad(), rawLinesByteLength(), utf8ByteLength()

### Community 152 - "ToolDefinition"
Cohesion: 0.24
Nodes (7): createConversationTool, memTool, estimateTokens(), estimateToolsTokens(), messageBudgetTokens(), TestEstimateTokens(), ToolDefinition

### Community 153 - "DialogueSummary"
Cohesion: 0.17
Nodes (11): DialogueSummary, TestUsageServiceEmptySummaryAndErrors(), TestUsageServiceGetDialogueUsage(), costSummaryDTO(), NewUsageService(), toDialogueUsageDTO(), toOverallUsageDTO(), usageTokenStats() (+3 more)

### Community 154 - "JournalBounds"
Cohesion: 0.24
Nodes (5): fakeJournalOpener, clampJournalBounds(), TestClampJournalBounds(), TestJournalServiceOpenJournal(), JournalBounds

### Community 155 - ".executeTool"
Cohesion: 0.33
Nodes (7): fakeTool, toolExec, ToolResult, encodeToolError(), errorToolResult(), isJSONObject(), ToolCall

### Community 156 - "AppTool"
Cohesion: 0.31
Nodes (4): AppTool, overlayRegistry, toolRegistry, TestNewToolRegistry()

### Community 158 - "Record"
Cohesion: 0.16
Nodes (11): fromUsageRecordRow(), toUsageInsertRow(), fakeRepo, recordingUsageRepo, Outcome, Record, estimateCost(), roundedMicros() (+3 more)

### Community 160 - "domain/usage_test.go"
Cohesion: 0.26
Nodes (14): MessageCosts(), NewRecord(), baseRecord(), floatPtr(), int64Ptr(), TestMessageCosts(), TestMessageCostsRoundingKeepsComponentsSummingToTotal(), TestNewRecordCostMath() (+6 more)

### Community 161 - "blockingSink"
Cohesion: 0.21
Nodes (3): blockingSink, panicOnceSink, VoiceReplyDeltaEvent

### Community 163 - ".AttachMainWindow"
Cohesion: 0.29
Nodes (3): fakeMainWindow, journalMainWindow, wailsMainWindow

### Community 164 - "sync.Mutex"
Cohesion: 0.05
Nodes (21): controlledDialogueReply, countingDialogueStream, dialogueRequest, fakeConversation, fakeDialogue, fakeReplyStream, lockedBuffer, replyOrErr (+13 more)

### Community 165 - ".SpeechEnded"
Cohesion: 0.53
Nodes (5): SpeechSegment, NewSpeechSegment(), TestNewSpeechSegment(), TestVoiceSessionEventPayloads(), TestVoiceSessionSpeechEndedRejectsInvalidSegment()

### Community 166 - "ChatMessage"
Cohesion: 0.46
Nodes (7): requestBudget, messagesTokens(), messageTokens(), splitHistoryUnits(), trimHistoryToBudget(), unfittedBudget(), ChatMessage

### Community 167 - "toolCallAccumulator"
Cohesion: 0.33
Nodes (3): pendingToolCall, toolCallAccumulator, ToolCallDelta

### Community 168 - "usage-boundaries"
Cohesion: 0.67
Nodes (3): usage-boundaries, deny, files

### Community 169 - "voice-boundaries"
Cohesion: 0.67
Nodes (3): voice-boundaries, deny, files

## Knowledge Gaps
- **3 isolated node(s):** `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006`
  These have ≤1 connection - possible missing edges. (Counts symbols only; 588 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **19 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Run()` connect `Run` to `Store`, `Dependencies`, `ProfileCatalog`, `logging_test.go`, `NewProfilesService`, `go_pkg_github_com_stretchr_testify_require`, `go_pkg_context`, `NewConversationID`, `newTestDB`, `db_test.go`, `SpeechUsageEntry`, `config/config.go`, `setupWithOptions`, `EventSink`, `NewJournalService`, `fakeSettingsBackend`, `.Open`, `logfile_test.go`, `setupWindowed`, `journalAdapter`, `newTestService`, `NewConversationID`, `testStore`, `wailsJournalHost`, `context.Context`, `Kind`, `DialogueSummary`, `.AttachMainWindow`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **What connects `CGO_ENABLED`, `github.com/lynvael/Lily`, `ADR-0006` to the rest of the system?**
  _3 weakly-connected nodes found - possible missing edges._
- **Should `SettingsScreen.tsx` be split into smaller, more focused modules?**
  _Cohesion score 0.04880581516095535 - nodes in this community are weakly interconnected._
- **Why does `Service` connect `Service` to `turnState`, `ProfileID`, `Dependencies`, `go_pkg_time`, `fakePlaybackStream`, `fakeCaptureStream`, `time.Duration`, `captureEchoStage`, `model_test.go`, `sync.Once`, `ReferenceRing`, `frameQueue`, `eventBuffer`, `DialogueStream`, `TestPhraseQueueBackpressure`, `capturePipeline`, `VoiceSession`, `gatedSink`, `context.Context`, `sync.Mutex`?**
  _High betweenness centrality (0.012) - this node is a cross-community bridge._
- **Should `turnState` be split into smaller, more focused modules?**
  _Cohesion score 0.14439946018893388 - nodes in this community are weakly interconnected._
- **Why does `countingSink` connect `sequenceSink` to `go_pkg_time`, `recordingSink`, `EventSink`, `VoiceReplyCancelledEvent`, `VoiceReplyDoneEvent`, `blockingSink`, `VoiceReplyFailedEvent`?**
  _High betweenness centrality (0.009) - this node is a cross-community bridge._
- **Should `ReplyStats` be split into smaller, more focused modules?**
  _Cohesion score 0.06729264475743349 - nodes in this community are weakly interconnected._