import { useEffect, useMemo, useState } from "react";
import { Button } from "../../components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "../../components/ui/card";
import { Label } from "../../components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "../../components/ui/select";
import { Slider } from "../../components/ui/slider";
import type { AudioDevice } from "../../lib/backend";
import { useVoiceStore } from "../../stores/voiceStore";
import { cn } from "cn";

/** Radix Select rejects empty item values: use a sentinel for "system default". */
const SYSTEM_DEFAULT_VALUE = "__system_default__";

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

interface AudioSettingsSectionProps {
  audioInputDevice: string;
  audioOutputDevice: string;
  onAudioInputDeviceChange: (id: string) => void;
  onAudioOutputDeviceChange: (id: string) => void;
  playbackVolume: number;
  onPlaybackVolumeChange: (values: number[]) => void;
}

export function AudioSettingsSection({
  audioInputDevice,
  audioOutputDevice,
  onAudioInputDeviceChange,
  onAudioOutputDeviceChange,
  playbackVolume,
  onPlaybackVolumeChange,
}: AudioSettingsSectionProps) {
  const voiceAvailable = useVoiceStore((state) => state.available);
  const voiceStatusLoaded = useVoiceStore((state) => state.statusLoaded);
  const devices = useVoiceStore((state) => state.devices);
  const devicesLoading = useVoiceStore((state) => state.devicesLoading);
  const devicesLoaded = useVoiceStore((state) => state.devicesLoaded);
  const devicesError = useVoiceStore((state) => state.devicesError);
  const micLevel = useVoiceStore((state) => state.micLevel);
  const monitorError = useVoiceStore((state) => state.monitorError);
  const loadAudioDevices = useVoiceStore((state) => state.loadAudioDevices);
  const startMicMonitor = useVoiceStore((state) => state.startMicMonitor);
  const stopMicMonitor = useVoiceStore((state) => state.stopMicMonitor);

  const [monitorRetry, setMonitorRetry] = useState(0);

  // Stale bindings report devices.available=false while voice status may still
  // say available; trust the device probe once it has loaded.
  const devicesUnavailable = devicesLoaded && devices?.available === false;
  const audioUsable = voiceStatusLoaded && voiceAvailable && !devicesUnavailable;

  useEffect(() => {
    if (!audioUsable) {
      return;
    }
    void loadAudioDevices();
  }, [audioUsable, loadAudioDevices]);

  // StartMicMonitor supersedes the previous monitor in Go, so device changes
  // and retries only start a new monitor (no stop→start race).
  useEffect(() => {
    if (!audioUsable || !devicesLoaded) {
      return;
    }
    void startMicMonitor(audioInputDevice);
  }, [audioUsable, devicesLoaded, audioInputDevice, monitorRetry, startMicMonitor]);

  // Stop the monitor only when the Audio tab unmounts or audio becomes unusable.
  useEffect(() => {
    if (!audioUsable) {
      return;
    }
    return () => {
      void stopMicMonitor();
    };
  }, [audioUsable, stopMicMonitor]);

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
  const levelPercent = audioUsable ? Math.round(micLevel * 100) : 0;
  const volumePercent = Math.round(playbackVolume * 100);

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
              disabled={selectsDisabled}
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
              Applies the next time you turn the microphone on.
            </p>
          </div>

          <div className="flex flex-col gap-2">
            <Label htmlFor="audio-output-device">Speaker (output)</Label>
            <Select
              value={audioOutputDevice || SYSTEM_DEFAULT_VALUE}
              onValueChange={(value) =>
                onAudioOutputDeviceChange(value === SYSTEM_DEFAULT_VALUE ? "" : value)
              }
              disabled={selectsDisabled}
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
          <div className="flex items-center justify-between gap-3">
            <p className="text-xs text-destructive">{devicesError}</p>
            <Button variant="outline" size="xs" onClick={() => void loadAudioDevices()}>
              Retry
            </Button>
          </div>
        )}

        <div className="flex flex-col gap-2">
          <Label id="mic-level-label">Microphone level</Label>
          <div
            role="meter"
            aria-labelledby="mic-level-label"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={levelPercent}
            aria-disabled={!audioUsable || undefined}
            className={cn(
              "h-2 w-full overflow-hidden rounded-full bg-muted",
              (!audioUsable || monitorError) && "opacity-50",
            )}
          >
            <div
              className="h-full rounded-full bg-primary transition-[width] duration-100"
              style={{ width: `${levelPercent}%` }}
            />
          </div>
          {monitorError ? (
            <div className="flex items-center justify-between gap-3">
              <p className="text-xs text-destructive" role="alert">
                {monitorError}
              </p>
              <Button
                variant="outline"
                size="xs"
                onClick={() => setMonitorRetry((count) => count + 1)}
                disabled={!audioUsable}
              >
                Retry
              </Button>
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">
              {!audioUsable
                ? "Microphone test is unavailable."
                : levelPercent > 3
                  ? "Microphone is picking up sound."
                  : "Speak to test the microphone."}
            </p>
          )}
        </div>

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
            onValueChange={onPlaybackVolumeChange}
          />
          <p className="text-xs text-muted-foreground">
            {voiceStatusLoaded && !voiceAvailable
              ? "Live playback is unavailable in this build; the value is still saved."
              : "Applies to playback immediately and is saved automatically."}
          </p>
        </div>
      </CardContent>
    </Card>
  );
}
