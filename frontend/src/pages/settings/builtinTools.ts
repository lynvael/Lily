export interface BuiltinTool {
  id: string;
  name: string;
  description: string;
  note?: string;
}

export const BUILTIN_TOOLS: readonly BuiltinTool[] = [
  {
    id: "datetime",
    name: "Current time",
    description:
      "Returns the current local and UTC date and time, time zone, weekday and Unix timestamp.",
  },
  {
    id: "read_file",
    name: "Read file",
    description:
      "Reads a UTF-8 text file inside Lily's workspace; secret-like files are excluded and content is limited to 64 KiB.",
  },
  {
    id: "list_directory",
    name: "List directory",
    description:
      "Lists files and folders inside Lily's workspace without recursion; secret-like entries are excluded and results are limited to 200 entries.",
  },
  {
    id: "open_application",
    name: "Open application",
    description:
      "Opens an allowlisted desktop application without arguments: Notepad, Calculator, File Explorer, Paint or Settings.",
  },
  {
    id: "clipboard",
    name: "Clipboard",
    description: "Reads or writes plain text on the Windows system clipboard on demand.",
    note: "Clipboard text can be sent to the model provider and is stored in local chat history with the tool call and result.",
  },
  {
    id: "system_info",
    name: "System info",
    description:
      "Returns safe system facts: operating system, architecture, CPU count, OS version and total memory.",
  },
];
