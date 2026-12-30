import { create } from "zustand";
import {
  getBackend,
  type EngineProfile,
  type ProfileInput,
  type ProfilesSnapshot,
  type SecretStatus,
} from "../../shared/api/backend";
import { errorMessage } from "../../shared/lib/utils";

interface ProfilesState {
  snapshot: ProfilesSnapshot | null;
  loading: boolean;
  error: string | null;
  /** Statuses returned by SetSecret/ClearSecret for refs not yet used by a saved profile. */
  secretStatuses: Record<string, SecretStatus>;

  load: () => Promise<void>;
  reload: () => Promise<void>;
  createProfile: (input: ProfileInput) => Promise<EngineProfile>;
  updateProfile: (input: ProfileInput) => Promise<EngineProfile>;
  deleteProfile: (type: string, id: string) => Promise<void>;
  setSecret: (ref: string, value: string) => Promise<SecretStatus>;
  clearSecret: (ref: string) => Promise<SecretStatus>;
  dismissError: () => void;
}

function applySecretStatus(snapshot: ProfilesSnapshot, status: SecretStatus): ProfilesSnapshot {
  const ref = status.ref.trim();
  if (!ref) {
    return snapshot;
  }
  return {
    ...snapshot,
    profiles: snapshot.profiles.map((profile) =>
      profile.secretRef.trim() === ref
        ? {
            ...profile,
            hasSecret: status.hasSecret,
            secretSource: status.source,
            keyringStored: status.keyringStored,
            keyringAvailable: status.keyringAvailable,
          }
        : profile,
    ),
  };
}

export const useProfilesStore = create<ProfilesState>()((set, get) => {
  async function refresh(): Promise<void> {
    try {
      set({ snapshot: await getBackend().getProfiles(), error: null });
    } catch (error) {
      set({ error: errorMessage(error) });
    }
  }

  return {
    snapshot: null,
    loading: false,
    error: null,
    secretStatuses: {},

    load: async () => {
      if (get().snapshot || get().loading) {
        return;
      }
      await get().reload();
    },

    reload: async () => {
      if (get().loading) {
        return;
      }
      set({ loading: true, error: null });
      try {
        set({ snapshot: await getBackend().getProfiles(), loading: false });
      } catch (error) {
        set({ loading: false, error: errorMessage(error) });
      }
    },

    createProfile: async (input) => {
      const created = await getBackend().createProfile(input);
      await refresh();
      return created;
    },

    updateProfile: async (input) => {
      const updated = await getBackend().updateProfile(input);
      await refresh();
      return updated;
    },

    deleteProfile: async (type, id) => {
      await getBackend().deleteProfile(type, id);
      await refresh();
    },

    setSecret: async (ref, value) => {
      const status = await getBackend().setSecret(ref, value);
      set((state) => ({
        secretStatuses: { ...state.secretStatuses, [status.ref]: status },
        snapshot: state.snapshot ? applySecretStatus(state.snapshot, status) : null,
      }));
      await refresh();
      return status;
    },

    clearSecret: async (ref) => {
      const status = await getBackend().clearSecret(ref);
      set((state) => ({
        secretStatuses: { ...state.secretStatuses, [status.ref]: status },
        snapshot: state.snapshot ? applySecretStatus(state.snapshot, status) : null,
      }));
      await refresh();
      return status;
    },

    dismissError: () => set({ error: null }),
  };
});
