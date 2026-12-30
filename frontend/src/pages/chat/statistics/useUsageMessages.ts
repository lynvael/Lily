import { useCallback, useRef, useState } from "react";
import { getBackend, type UsageMessage } from "../../../shared/api/backend";
import { errorMessage } from "../../../shared/lib/utils";
import {
  appendNewerWindow,
  appendOlderWindow,
  createNewestWindow,
  type PageWindow,
} from "../../../shared/lib/pageWindow";

export const USAGE_MESSAGES_PAGE_LIMIT = 50;

const keyOfMessage = (message: UsageMessage): string => message.messageId;

export interface UsageMessagesState {
  messages: UsageMessage[];
  loaded: boolean;
  olderCursor: string;
  newerCursor: string;
  loading: boolean;
  loadingOlder: boolean;
  loadingNewer: boolean;
  error: string | null;
  olderError: string | null;
  newerError: string | null;
}

export interface UsageMessagesController extends UsageMessagesState {
  loadNewest: () => Promise<void>;
  loadOlder: () => Promise<void>;
  loadNewer: () => Promise<void>;
  invalidate: () => void;
}

/** Latest-request-wins paged usage detail window (newest page first, ascending). */
export function useUsageMessages(): UsageMessagesController {
  const [state, setState] = useState<UsageMessagesState>(() => ({
    messages: [],
    loaded: false,
    olderCursor: "",
    newerCursor: "",
    loading: true,
    loadingOlder: false,
    loadingNewer: false,
    error: null,
    olderError: null,
    newerError: null,
  }));
  const windowRef = useRef<PageWindow<UsageMessage>>(
    createNewestWindow(
      { items: [], olderCursor: "", newerCursor: "" },
      keyOfMessage,
    ),
  );
  const newestSeq = useRef(0);
  const olderSeq = useRef(0);
  const newerSeq = useRef(0);

  const loadNewest = useCallback(async () => {
    const seq = ++newestSeq.current;
    olderSeq.current += 1;
    newerSeq.current += 1;
    setState((previous) => ({
      ...previous,
      loading: true,
      loadingOlder: false,
      loadingNewer: false,
      error: null,
    }));
    try {
      const page = await getBackend().getUsageMessages(
        "",
        "older",
        USAGE_MESSAGES_PAGE_LIMIT,
      );
      if (seq !== newestSeq.current) {
        return;
      }
      const nextWindow = createNewestWindow(
        {
          items: page.messages,
          olderCursor: page.olderCursor,
          newerCursor: page.newerCursor,
        },
        keyOfMessage,
      );
      windowRef.current = nextWindow;
      setState((previous) => ({
        ...previous,
        messages: nextWindow.items,
        loaded: true,
        olderCursor: nextWindow.olderCursor,
        newerCursor: nextWindow.newerCursor,
        loading: false,
        loadingOlder: false,
        loadingNewer: false,
        error: null,
        olderError: null,
        newerError: null,
      }));
    } catch (caught) {
      if (seq !== newestSeq.current) {
        return;
      }
      setState((previous) => ({
        ...previous,
        loading: false,
        error: errorMessage(caught),
      }));
    }
  }, []);

  const loadOlder = useCallback(async () => {
    const cursor = windowRef.current.olderCursor;
    if (!cursor) {
      return;
    }
    const historyAtStart = newestSeq.current;
    const seq = ++olderSeq.current;
    setState((previous) => ({ ...previous, loadingOlder: true, olderError: null }));
    try {
      const page = await getBackend().getUsageMessages(
        cursor,
        "older",
        USAGE_MESSAGES_PAGE_LIMIT,
      );
      if (seq !== olderSeq.current || historyAtStart !== newestSeq.current) {
        return;
      }
      const nextWindow = appendOlderWindow(
        windowRef.current,
        {
          items: page.messages,
          olderCursor: page.olderCursor,
          newerCursor: page.newerCursor,
        },
        keyOfMessage,
      );
      windowRef.current = nextWindow;
      setState((previous) => ({
        ...previous,
        messages: nextWindow.items,
        olderCursor: nextWindow.olderCursor,
        newerCursor: nextWindow.newerCursor,
        loadingOlder: false,
        olderError: null,
      }));
    } catch (caught) {
      if (seq !== olderSeq.current || historyAtStart !== newestSeq.current) {
        return;
      }
      setState((previous) => ({
        ...previous,
        loadingOlder: false,
        olderError: errorMessage(caught),
      }));
    }
  }, []);

  const loadNewer = useCallback(async () => {
    const cursor = windowRef.current.newerCursor;
    if (!cursor) {
      return;
    }
    const historyAtStart = newestSeq.current;
    const seq = ++newerSeq.current;
    setState((previous) => ({ ...previous, loadingNewer: true, newerError: null }));
    try {
      const page = await getBackend().getUsageMessages(
        cursor,
        "newer",
        USAGE_MESSAGES_PAGE_LIMIT,
      );
      if (seq !== newerSeq.current || historyAtStart !== newestSeq.current) {
        return;
      }
      const nextWindow = appendNewerWindow(
        windowRef.current,
        {
          items: page.messages,
          olderCursor: page.olderCursor,
          newerCursor: page.newerCursor,
        },
        keyOfMessage,
      );
      windowRef.current = nextWindow;
      setState((previous) => ({
        ...previous,
        messages: nextWindow.items,
        olderCursor: nextWindow.olderCursor,
        newerCursor: nextWindow.newerCursor,
        loadingNewer: false,
        newerError: null,
      }));
    } catch (caught) {
      if (seq !== newerSeq.current || historyAtStart !== newestSeq.current) {
        return;
      }
      setState((previous) => ({
        ...previous,
        loadingNewer: false,
        newerError: errorMessage(caught),
      }));
    }
  }, []);

  const invalidate = useCallback(() => {
    newestSeq.current += 1;
    olderSeq.current += 1;
    newerSeq.current += 1;
  }, []);

  return { ...state, loadNewest, loadOlder, loadNewer, invalidate };
}
