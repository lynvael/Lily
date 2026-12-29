import { useState } from "react";
import {
  defaultActivityExpansionStorage,
  isDetailExpanded,
  isGroupExpanded,
  isSummaryExpanded,
  readActivityExpansion,
  replaceMessageExpansion,
  toggleDetailExpanded,
  toggleGroupExpanded,
  toggleSummaryExpanded,
  writeActivityExpansion,
  type ActivityExpansionState,
} from "./activityExpansion";

export interface ActivityExpansionController {
  summaryExpanded: boolean;
  isGroupExpanded: (groupId: string) => boolean;
  isDetailExpanded: (detailId: string) => boolean;
  toggleSummary: () => void;
  toggleGroup: (groupId: string) => void;
  toggleDetail: (detailId: string) => void;
}

export function useActivityExpansion(messageId: string): ActivityExpansionController {
  const [state, setState] = useState<ActivityExpansionState>(() =>
    readActivityExpansion(defaultActivityExpansionStorage()),
  );

  const commit = (next: ActivityExpansionState): void => {
    const storage = defaultActivityExpansionStorage();
    if (storage !== null) {
      const stored = readActivityExpansion(storage);
      const merged = replaceMessageExpansion(stored, messageId, next[messageId]);
      writeActivityExpansion(merged, storage);
    }
    setState(next);
  };

  return {
    summaryExpanded: isSummaryExpanded(state, messageId),
    isGroupExpanded: (groupId) => isGroupExpanded(state, messageId, groupId),
    isDetailExpanded: (detailId) => isDetailExpanded(state, messageId, detailId),
    toggleSummary: () => commit(toggleSummaryExpanded(state, messageId)),
    toggleGroup: (groupId) => commit(toggleGroupExpanded(state, messageId, groupId)),
    toggleDetail: (detailId) => commit(toggleDetailExpanded(state, messageId, detailId)),
  };
}
