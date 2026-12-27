import { ErrorNotice } from "../../components/common/ErrorNotice";
import { useChatStore } from "../../stores/chatStore";

export function ErrorBanner() {
  const error = useChatStore((state) => state.error);
  const dismissError = useChatStore((state) => state.dismissError);
  const loadingList = useChatStore((state) => state.loadingList);
  const historyFetching = useChatStore((state) => state.historyFetching);
  const loadConversations = useChatStore((state) => state.loadConversations);
  const retryLoadMessages = useChatStore((state) => state.retryLoadMessages);

  if (!error) {
    return null;
  }

  let retry: { onRetry: () => void; retrying: boolean } | undefined;
  if (error.operation === "conversation.list") {
    retry = {
      onRetry: () => void loadConversations(),
      retrying: loadingList,
    };
  } else if (error.operation === "history.load") {
    retry = {
      onRetry: () => void retryLoadMessages(),
      retrying: historyFetching,
    };
  }

  return (
    <ErrorNotice
      operation={error.operation}
      diagnostic={error.diagnostic}
      onRetry={retry?.onRetry}
      retrying={retry?.retrying}
      onDismiss={dismissError}
      className="mx-6 mt-3"
    />
  );
}
