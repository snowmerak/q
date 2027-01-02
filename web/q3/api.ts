export type Theme = "system" | "light" | "dark";
export type LoomGC = {
  disabled: boolean;
  trigger_ratio: number;
  target_ratio: number;
  grace_hours: number;
};
export type Prompt = {
  ID: string;
  AutoGuard?: boolean;
  Tool: string;
  Question: string;
  Arguments: string;
};
export type Exchange = { Question: string; Answer: string };
export type Step = {
  Tool: string;
  State: "running" | "done" | "failed";
  Exchange?: Exchange;
  ExchangeID?: string;
  Details?: { Label: string; Value: string }[];
  Result?: string;
  Loom?: string;
};
export type Attachment = { Name: string; MIME: string; Size: number };
type ContextWindow = { Estimated?: boolean; Used: number; Limit: number; Model: string };
export type Status = {
  Attachments?: Attachment[];
  RestoreDraft?: boolean;
  ContextVersion?: number;
  Lines?: Message[];
  Window?: ContextWindow;
  Phase: string;
  Preview: string;
  Steps: Step[] | null;
  ID: string;
  Agent: string;
  Session: string;
  Action: string;
  Text: string;
  Error: string;
  Warning: string;
  Busy: boolean;
  Prompt: Prompt | null;
};
export type Message = { Attachments?: Attachment[]; Role: string; Text: string; Steps?: Step[]; Submitted?: boolean };
export type WorkItem = {
  id: string;
  text: string;
  next_action?: string;
  result?: string;
  source?: string;
};
export type SessionContext = {
  Objective: string;
  Work: {
    revision: number;
    active_work?: WorkItem[];
    previous_work?: WorkItem[];
    facts?: WorkItem[];
  };
  Compacted: number;
  Summary?: Record<string, string[]>;
  SummaryText?: string;
  Notes?: string;
  Profile: Record<string, string>;
};
export type Thread = {
  ID: string;
  Title: string;
  Project: string;
  Pending: boolean;
};
export type AgentModels = { Chat: string; Review: string; Decisions: string };
export type AgentLabel = { ID: string; Alias: string; Models: AgentModels };
export type Activity = Record<string, { Action: string; Session: string; Waiting: boolean }>;
export type Metric = {
  Kind: string;
  Model: string;
  Calls: number;
  Failed: number;
  Cancelled: number;
  Reported: number;
  CacheRead: number;
  CacheWrite: number;
  CacheReadsReported: number;
  CacheWritesReported: number;
  CacheHitTokens: number;
  CacheInputTokens: number;
  Input: number;
  Output: number;
  Total: number;
  Millis: number;
};
type RequestUsage = {
  Model: string;
  Millis: number;
  Input: number;
  CacheRead: number | null;
};
export type Compaction = RequestUsage & {
  At: number;
  Mode: string;
  Manual: boolean;
  Before: number;
  After: number;
  Calls: number;
  Replay: RequestUsage | null;
};
export type View = {
  Window: ContextWindow;
  SessionUsage: Metric[] | null;
  Compactions: Compaction[] | null;
  Usage: Metric[] | null;
  Revision: number;
  Theme: Theme | "";
  IdleSeconds: number;
  Agents: AgentLabel[] | null;
  Agent: string;
  Sessions: Thread[] | null;
  Recall: { ID: string; Source: string; Text: string }[] | null;
  Earlier: number;
  SelectedSession: string;
  Messages: Message[] | null;
  Status: Status;
  Native: boolean;
  Model: string;
  Models: string[];
  Profile: Record<string, string>;
  Compacted: number;
  Traits:
    | {
        ID: string;
        Kind: string;
        Project: boolean;
        Text: string;
        Evidence: string[] | null;
      }[]
    | null;
  Reviews: number;
  Skills: number;
  Knowledge: number;
  LastReview: string;
  CanLearn: boolean;
  Project: string;
  Objective: string;
  Executing: string;
  Pending: boolean;
  MemoryModel: string;
  Decisions: string;
  Search: string;
  Embedding: string;
};
export type Selection = { Agent: string; Session: string; Project: string };
export type Panel =
  | "agents"
  | "deleteSession"
  | "project"
  | "memory"
  | "usage"
  | "settings"
  | "model"
  | "documents"
  | "";
export const blank: Selection = { Agent: "", Session: "", Project: "" };
const key = location.hash.slice(1) || sessionStorage.getItem("q3-key") || "";
if (location.hash) {
  sessionStorage.setItem("q3-key", key);
  history.replaceState(null, "", location.pathname);
}
export async function api<T>(Action: string, params: object = {}, files?: File[]): Promise<T> {
  const request = JSON.stringify({ Action, ...params });
  const headers = new Headers({ Authorization: "Bearer " + key });
  let body: string | FormData = request;
  if (files?.length) {
    body = new FormData();
    body.append("request", request);
    for (const file of files) body.append("file", file);
  } else {
    headers.set("Content-Type", "application/json");
  }
  const r = await fetch("/api", {
    method: "POST",
    headers,
    body,
  });
  if (!r.ok) throw new Error((await r.text()).trim());
  return r.json();
}
export function name(path: string) {
  return path.split(/[\\/]/).filter(Boolean).pop() || path;
}
export function errorMessage(err: unknown) {
  const message = err instanceof Error ? err.message : String(err);
  if (message.includes("unique, nonempty alias"))
    return "쓸 수 없는 별칭이거나 이미 사용 중입니다.";
  if (message.includes("Failed to fetch"))
    return "Q3에 연결할 수 없습니다. 실행 중인지 확인해 주세요.";
  return message;
}
