// Mirrors Go domain defaults and limits (internal/settings/domain/settings.go,
// backend generation defaults); keep both sides in sync.

export const DEFAULT_NOISE_SUPPRESSION = true;
export const DEFAULT_NOISE_SUPPRESSION_DB = 15;
export const DEFAULT_MIC_SENSITIVITY_DB = -50;
export const MIN_MIC_SENSITIVITY_DB = -80;
export const MAX_MIC_SENSITIVITY_DB = 0;
export const DEFAULT_FRAGMENT_SILENCE_MS = 200;
export const MIN_FRAGMENT_SILENCE_MS = 1;
export const MAX_FRAGMENT_SILENCE_MS = 10000;
export const DEFAULT_SEND_SILENCE_MS = 2500;
export const MIN_SEND_SILENCE_MS = 1;
export const MAX_SEND_SILENCE_MS = 60000;
export const DEFAULT_TTS_PHRASE_LIMIT_RUNES = 120;
export const DEFAULT_PRESERVE_THINKING = true;
export const DEFAULT_BARGE_IN = true;
export const DEFAULT_MICROPHONE_ENABLED = true;
export const DEFAULT_LILY_VOICE_ENABLED = true;
export const MIN_TTS_PHRASE_LIMIT_RUNES = 20;
export const MAX_TTS_PHRASE_LIMIT_RUNES = 1000;
export const TTS_PHRASE_LIMIT_STEP_RUNES = 10;
export const MAX_TTS_VOICE_LENGTH = 100;
export const MAX_ARBITER_PROMPT_LENGTH = 8000;
export const DEFAULT_MAX_TOKENS = 2048;
