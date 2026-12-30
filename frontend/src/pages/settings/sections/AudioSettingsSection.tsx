import { useEffect, useMemo, useRef, useState } from "react";
import { ErrorNotice } from "../../../shared/ui/ErrorNotice";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../../shared/ui/card";
import { Label } from "../../../shared/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../../shared/ui/select";
import { Input } from "../../../shared/ui/input";
import { Slider } from "../../../shared/ui/slider";
import { getBackend, type AudioDevice } from "../../../shared/api/backend";
import {
  DEFAULT_MICROPHONE_ENABLED,
  MAX_MIC_SENSITIVITY_DB,
  MIN_MIC_SENSITIVITY_DB,
} from "../../../shared/api/defaults";
import { errorMessage } from "../../../shared/lib/utils";
import { useSettingsStore } from "../../../entities/settings";
import { useVoiceStore } from "../../../entities/voice";
import { useVoiceMicLevelEvents } from "../../../widgets/voice-panel";
import { cn } from "cn";
import { dbfsToPercent, formatDbfs } from "../micSensitivity";

/** Radix Select rejects empty item values: use a sentinel for "system default". */
const SYSTEM_DEFAULT_VALUE = "__system_default__";

function AudioMicLevelTest({
  audioUsable,
  microphoneEnabled,
  onRetry,
}: {
  audioUsable: boolean;
  microphoneEnabled: boolean;
  onRetry: () => void;
}) {
  useVoiceMicLevelEvents();
  const micLevel = useVoiceStore((state) => state.micLevel);
  const monitorError = useVoiceStore((state) => state.monitorError);
  const micTestEnabled = audioUsable && microphoneEnabled;
  const levelPercent = micTestEnabled ? Math.round(micLevel * 100) : 0;
  const showMonitorError = microphoneEnabled && monitorError !== null;

  return (
    <div className="flex flex-col gap-2">
      <Label id="mic-level-label">Microphone level</Label>
      <div
        role="meter"
        aria-labelledby="mic-level-label"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={levelPercent}
        aria-disabled={!micTestEnabled || undefined}
        className={cn(
          "h-2 w-full overflow-hidden rounded-full bg-muted",
          (!micTestEnabled || monitorError) && "opacity-50",
        )}
      >
        <div
          className="h-full rounded-full bg-primary transition-[width] duration-100"
          style={{ width: `${levelPercent}%` }}
        />
      </div>
      {showMonitorError ? (
        <ErrorNotice
          operation="audio.monitor"
          diagnostic={monitorError}
          onRetry={micTestEnabled ? onRetry : undefined}
        />
      ) : (
        <p className="text-xs text-muted-foreground">
          {!microphoneEnabled
            ? "Microphone is off in Settings → Voice."
            : !audioUsable
              ? "Microphone test is unavailable."
              : levelPercent > 3
                ? "Microphone is picking up sound."
                : "Speak to test the microphone."}
        </p>
      )}
    </div>
  );
}

function MicSensitivityControl({
  value,
  onValueChange,
  audioUsable,
  microphoneEnabled,
}: {
  value: number;
  onValueChange: (values: number[]) => void;
  audioUsable: boolean;
  microphoneEnabled: boolean;
}) {
  useVoiceMicLevelEvents();
  const micInputDbfs = useVoiceStore((state) => state.micInputDbfs);
  const micProcessed = useVoiceStore((state) => state.micProcessed);
  const monitorError = useVoiceStore((state) => state.monitorError);
  const micTestEnabled = audioUsable && microphoneEnabled;
  const visibleInputDbfs =
    micTestEnabled && monitorError === null ? micInputDbfs : null;
  const inputPercent =
    visibleInputDbfs !== null ? dbfsToPercent(visibleInputDbfs) : 0;
  const thresholdPercent = dbfsToPercent(value);
  const showRawPreview = visibleInputDbfs !== null && micProcessed === false;
  const trackClassName = cn(
    "h-2 w-full overflow-hidden rounded-full bg-muted",
    (!micTestEnabled || monitorError) && "opacity-50",
  );

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-4">
        <Label id="mic-sensitivity-label" htmlFor="mic-sensitivity">
          Microphone sensitivity
        </Label>
        <span className="text-sm text-muted-foreground tabular-nums">{value} dBFS</span>
      </div>

      <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
        <span id="mic-sensitivity-input-label">Input level</span>
        <span className="flex items-center gap-2">
          {showRawPreview && <span>Raw input preview</span>}
          <span className="tabular-nums">
            {visibleInputDbfs !== null ? formatDbfs(visibleInputDbfs) : "No input data"}
          </span>
        </span>
      </div>

      <div className="relative h-2">
        {visibleInputDbfs !== null ? (
          <div
            role="meter"
            aria-labelledby="mic-sensitivity-input-label"
            aria-valuemin={MIN_MIC_SENSITIVITY_DB}
            aria-valuemax={MAX_MIC_SENSITIVITY_DB}
            aria-valuenow={Math.round(visibleInputDbfs)}
            aria-valuetext={formatDbfs(visibleInputDbfs)}
            className={trackClassName}
          >
            <div
              className="h-full rounded-full bg-primary transition-[width] duration-100"
              style={{ width: `${inputPercent}%` }}
            />
          </div>
        ) : (
          <div aria-hidden="true" className={trackClassName} />
        )}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-y-0 w-0.5 -translate-x-1/2 rounded-full bg-foreground/80"
          style={{ left: `${thresholdPercent}%` }}
        />
      </div>

      <Slider
        id="mic-sensitivity"
        aria-labelledby="mic-sensitivity-label"
        aria-describedby="mic-sensitivity-hint"
        min={MIN_MIC_SENSITIVITY_DB}
        max={MAX_MIC_SENSITIVITY_DB}
        step={1}
        value={[value]}
        onValueChange={onValueChange}
      />

      <div
        className="flex justify-between text-xs text-muted-foreground tabular-nums"
        aria-hidden="true"
      >
        <span>{MIN_MIC_SENSITIVITY_DB} dBFS</span>
        <span>{MAX_MIC_SENSITIVITY_DB} dBFS</span>
      </div>

      <p id="mic-sensitivity-hint" className="text-xs text-muted-foreground">
        Only affects when speech starts. Lower values pick up quieter voices. 0 dBFS is
        full scale.
      </p>
    </div>
  );
}

function withSelectedDevice(
  devices: AudioDevice[],
  selectedId: string,
  missingLabel: string,
): AudioDevice[] {
  if (selectedId === "" || devices.some((device) => device.id === selectedId)) {
    return devices;
  }
  return [...devices, { id: selectedId, name: missingLabel, isDefault: false }];
}

function deviceLabel(device: AudioDevice): string {
  return device.isDefault ? `${device.name} (default)` : device.name;
}

function parseDelayMs(raw: string): number {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return Number.NaN;
  }
  return Number(trimmed);
}

function DictationDelayField({
  id,
  label,
  value,
  error,
  hint,
  onChange,
}: {
  id: string;
  label: string;
  value: number;
  error: string | null;
  hint: string;
  onChange: (value: number) => void;
}) {
  const errorId = `${id}-error`;
  const hintId = `${id}-hint`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="number"
        inputMode="numeric"
        min={1}
        step={1}
        value={Number.isFinite(value) ? value : ""}
        onChange={(event) => onChange(parseDelayMs(event.target.value))}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? errorId : hintId}
      />
      {error ? (
        <p id={errorId} className="text-xs text-destructive">
          {error}
        </p>
      ) : (
        <p id={hintId} className="text-xs text-muted-foreground">
          {hint}
        </p>
      )}
    </div>
  );
}

interface AudioSettingsSectionProps {
  audioInputDevice: string;
  audioOutputDevice: string;
  onAudioInputDeviceChange: (id: string) => void;
  onAudioOutputDeviceChange: (id: string) => void;
  micSensitivityDb: number;
  onMicSensitivityDbChange: (values: number[]) => void;
  fragmentSilenceMs: number;
  sendSilenceMs: number;
  fragmentSilenceError: string | null;
  sendSilenceError: string | null;
  onFragmentSilenceMsChange: (value: number) => void;
  onSendSilenceMsChange: (value: number) => void;
  playbackVolume: number;
  onPlaybackVolumeChange: (values: number[]) => void;
}

export function AudioSettingsSection({
  audioInputDevice,
  audioOutputDevice,
  onAudioInputDeviceChange,
  onAudioOutputDeviceChange,
  micSensitivityDb,
  onMicSensitivityDbChange,
  fragmentSilenceMs,
  sendSilenceMs,
  fragmentSilenceError,
  sendSilenceError,
  onFragmentSilenceMsChange,
  onSendSilenceMsChange,
  playbackVolume,
  onPlaybackVolumeChange,
}: AudioSettingsSectionProps) {
  const voiceAvailable = useVoiceStore((state) => state.available);
  const voiceStatusLoaded = useVoiceStore((state) => state.statusLoaded);
  const devices = useVoiceStore((state) => state.devices);
  const devicesLoading = useVoiceStore((state) => state.devicesLoading);
  const devicesLoaded = useVoiceStore((state) => state.devicesLoaded);
  const devicesError = useVoiceStore((state) => state.devicesError);
  const loadAudioDevices = useVoiceStore((state) => state.loadAudioDevices);
  const startMicMonitor = useVoiceStore((state) => state.startMicMonitor);
  const stopMicMonitor = useVoiceStore((state) => state.stopMicMonitor);
  const microphoneEnabled = useSettingsStore(
    (state) => state.settings?.microphoneEnabled ?? DEFAULT_MICROPHONE_ENABLED,
  );

  const [monitorRetry, setMonitorRetry] = useState(0);
  const [volumeError, setVolumeError] = useState<string | null>(null);
  const [volumeRetrying, setVolumeRetrying] = useState(false);
  const volumeAttemptRef = useRef(0);

  // Stale bindings report devices.available=false while voice status may still
  // say available; trust the device probe once it has loaded.
  const devicesUnavailable = devicesLoaded && devices?.available === false;
  const audioUsable = voiceStatusLoaded && voiceAvailable && !devicesUnavailable;
  const monitorEnabled = audioUsable && devicesLoaded && microphoneEnabled;

  useEffect(() => {
    if (!audioUsable) {
      return;
    }
    void loadAudioDevices();
  }, [audioUsable, loadAudioDevices]);

  // StartMicMonitor supersedes the previous monitor in Go, so device changes
  // and retries only start a new monitor (no stop→start race).
  useEffect(() => {
    if (!monitorEnabled) {
      return;
    }
    void startMicMonitor(audioInputDevice);
  }, [monitorEnabled, audioInputDevice, monitorRetry, startMicMonitor]);

  // Stop the monitor only when the Audio tab unmounts, audio becomes unusable
  // or the Microphone setting turns off.
  useEffect(() => {
    if (!monitorEnabled) {
      return;
    }
    return () => {
      void stopMicMonitor();
    };
  }, [monitorEnabled, stopMicMonitor]);

  const missingDeviceLabel = devicesLoaded
    ? "Unavailable device — select another"
    : "Loading devices…";
  const inputDevices = useMemo(
    () => withSelectedDevice(devices?.inputs ?? [], audioInputDevice, missingDeviceLabel),
    [devices, audioInputDevice, missingDeviceLabel],
  );
  const outputDevices = useMemo(
    () => withSelectedDevice(devices?.outputs ?? [], audioOutputDevice, missingDeviceLabel),
    [devices, audioOutputDevice, missingDeviceLabel],
  );

  const selectsDisabled =
    !audioUsable || (!devicesLoaded && !devicesError) || devicesLoading;
  const inputSelectDisabled = selectsDisabled || !microphoneEnabled;
  const outputSelectDisabled = selectsDisabled;
  const volumePercent = Math.round(playbackVolume * 100);

  const applyLiveVolume = async (volume: number): Promise<void> => {
    if (!voiceAvailable) {
      return;
    }
    const attempt = ++volumeAttemptRef.current;
    setVolumeRetrying(true);
    try {
      await getBackend().setVoiceVolume(volume);
      if (attempt === volumeAttemptRef.current) {
        setVolumeError(null);
      }
    } catch (error) {
      if (attempt === volumeAttemptRef.current) {
        setVolumeError(errorMessage(error));
      }
    } finally {
      if (attempt === volumeAttemptRef.current) {
        setVolumeRetrying(false);
      }
    }
  };

  const onVolumeChange = (values: number[]): void => {
    onPlaybackVolumeChange(values);
    const percent = values[0] ?? 0;
    void applyLiveVolume(percent / 100);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>Audio devices</CardTitle>
        <CardDescription>
          Microphone and speaker selection, input level test and output volume.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-5">
        {voiceStatusLoaded && !audioUsable && (
          <p className="text-xs text-muted-foreground">
            Voice is unavailable in this build; audio devices cannot be listed.
          </p>
        )}

        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div className="flex flex-col gap-2">
            <Label htmlFor="audio-input-device">Microphone (input)</Label>
            <Select
              value={audioInputDevice || SYSTEM_DEFAULT_VALUE}
              onValueChange={(value) =>
                onAudioInputDeviceChange(value === SYSTEM_DEFAULT_VALUE ? "" : value)
              }
              disabled={inputSelectDisabled}
            >
              <SelectTrigger id="audio-input-device" className="w-full">
                <SelectValue placeholder="System default" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={SYSTEM_DEFAULT_VALUE}>System default</SelectItem>
                {inputDevices.map((device) => (
                  <SelectItem key={device.id} value={device.id}>
                    {deviceLabel(device)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">
              {!microphoneEnabled
                ? "Microphone is off in Settings → Voice."
                : "Applies the next time you turn the microphone on."}
            </p>
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor="audio-output-device">Speaker (output)</Label>
            <Select
              value={audioOutputDevice || SYSTEM_DEFAULT_VALUE}
              onValueChange={(value) =>
                onAudioOutputDeviceChange(value === SYSTEM_DEFAULT_VALUE ? "" : value)
              }
              disabled={outputSelectDisabled}
            >
              <SelectTrigger id="audio-output-device" className="w-full">
                <SelectValue placeholder="System default" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={SYSTEM_DEFAULT_VALUE}>System default</SelectItem>
                {outputDevices.map((device) => (
                  <SelectItem key={device.id} value={device.id}>
                    {deviceLabel(device)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">Applies to the next voice reply.</p>
          </div>
        </div>

        {devicesError && (
          <ErrorNotice
            operation="audio.devices"
            diagnostic={devicesError}
            onRetry={() => void loadAudioDevices()}
            retrying={devicesLoading}
          />
        )}

        <AudioMicLevelTest
          audioUsable={audioUsable}
          microphoneEnabled={microphoneEnabled}
          onRetry={() => setMonitorRetry((count) => count + 1)}
        />

        <MicSensitivityControl
          value={micSensitivityDb}
          onValueChange={onMicSensitivityDbChange}
          audioUsable={audioUsable}
          microphoneEnabled={microphoneEnabled}
        />

        <div className="flex flex-col gap-2 border-t pt-5">
          <div className="flex items-center justify-between gap-4">
            <Label id="playback-volume-label" htmlFor="playback-volume">
              Output volume
            </Label>
            <span className="text-sm text-muted-foreground tabular-nums">{volumePercent}%</span>
          </div>
          <Slider
            id="playback-volume"
            aria-labelledby="playback-volume-label"
            min={0}
            max={100}
            step={1}
            value={[volumePercent]}
            onValueChange={onVolumeChange}
          />
          <p className="text-xs text-muted-foreground">
            {voiceStatusLoaded && !voiceAvailable
              ? "Live playback is unavailable in this build; the value is still saved."
              : "Applies to playback immediately and is saved automatically."}
          </p>
          {volumeError && (
            <ErrorNotice
              operation="audio.volume"
              diagnostic={volumeError}
              onRetry={
                voiceAvailable ? () => void applyLiveVolume(playbackVolume) : undefined
              }
              retrying={volumeRetrying}
            />
          )}
        </div>

        <div className="flex flex-col gap-4 border-t pt-5">
          <div>
            <h3 className="text-sm font-medium">Dictation pauses</h3>
            <p className="mt-1 text-xs text-muted-foreground">
              Measured from the end of speech. A fragment is recognized after the
              fragment pause; the whole voice draft is sent after the send pause.
            </p>
          </div>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <DictationDelayField
              id="fragment-silence-ms"
              label="Fragment pause (ms)"
              value={fragmentSilenceMs}
              error={fragmentSilenceError}
              hint="Default 200 ms. Renewed speech restarts the countdown and keeps earlier fragments."
              onChange={onFragmentSilenceMsChange}
            />
            <DictationDelayField
              id="send-silence-ms"
              label="Send pause (ms)"
              value={sendSilenceMs}
              error={sendSilenceError}
              hint="Default 2500 ms. Must be at least the fragment pause; pending recognition finishes before sending."
              onChange={onSendSilenceMsChange}
            />
          </div>
        </div>
      </CardContent>
    </Card>
  );
}
