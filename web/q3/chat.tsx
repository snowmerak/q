import { lazy, memo, Suspense, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import {
  ArrowUp,
  Paperclip,
  ChevronDown,
  FolderPlus,
  MessageCircle,
  MessageCircleQuestion,
  Square,
  Sparkle,
} from "lucide-react";
import Markdown, { type Components } from "react-markdown";
import breaks from "remark-breaks";
import gfm from "remark-gfm";
import {
  api,
  errorMessage,
  name,
  type Exchange,
  type Message,
  type View,
  type Step,
  type Selection,
  type Status,
  type Panel,
  type Prompt,
} from "./api";
import type { Drafts } from "./drafts";
import { Dialog } from "./panels";
import { Attachments, Uploads, mediaAccept } from "./media";
import { LoomPreview } from "./loom-preview";

export function Orb() {
  return (
    <div className="orb">
      <img src={new URL("./orb.png", import.meta.url).href} alt="" />
    </div>
  );
}

export function FirstAgent({
  create,
}: {
  create: (v: string) => Promise<void>;
}) {
  const [alias, setAlias] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <div className="first">
      <Orb />
      <h1>첫 에이전트를 만들어 볼까요?</h1>
      <p>
        목록에 표시할 별칭을 정해 주세요.
        <br />
        이름은 나중에 직접 입력하거나 채팅으로 알려 주세요.
      </p>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (busy || !alias.trim()) return;
          setBusy(true);
          try {
            await create(alias);
          } catch (e) {
            setError(errorMessage(e));
          } finally {
            setBusy(false);
          }
        }}
      >
        <input
          aria-label="별칭"
          placeholder="별칭을 입력하세요"
          autoFocus
          maxLength={60}
          value={alias}
          onChange={(e) => setAlias(e.target.value)}
        />
        <button className="primary" disabled={!alias.trim() || busy}>
          만들기
        </button>
      </form>
      {error && <p className="error">{error}</p>}
    </div>
  );
}

const MathMarkdown = lazy(() => import("./math-markdown"));
const components: Components = {
  img: ({ alt }) => <span>{alt}</span>,
  a: ({ children, href }) => (
    <span>
      {children} {href}
    </span>
  ),
};

const Answer = memo(function Answer({ text }: { text: string }) {
  const mayHaveMath =
    text.indexOf("$") !== text.lastIndexOf("$") ||
    /(?:`{3,}|~{3,})\s*math\b/.test(text);
  const plain = (
    <Markdown remarkPlugins={[gfm, breaks]} components={components}>
      {text}
    </Markdown>
  );
  return (
    <div className="markdown">
      {mayHaveMath ? (
        <Suspense fallback={plain}>
          <MathMarkdown text={text} components={components} />
        </Suspense>
      ) : (
        plain
      )}
    </div>
  );
});

const toolLabels: Record<string, string> = {
  response_write: "응답 초안 작성",
  response_append: "응답 이어 쓰기",
  response_read: "응답 초안 확인",
  response_edit: "응답 초안 수정",
  response_submit: "응답 제출",
  remember: "기억 저장",
  propose_value: "가치관 후보 제안",
  memory_set_active_work: "작업 기록",
  memory_complete_work: "작업 결과 기록",
  memory_record_fact: "확인한 사실 기록",
  memory_checkpoint: "작업 기억 확정",
  ask_to_user: "사용자에게 질문",
  search_archive: "기록 검색",
  get_archive_context: "앞뒤 문답 조회",
  get_archive_record: "원문 확인",
  search_skills: "스킬 검색",
  get_skill: "스킬 확인",
  get_skill_resource: "스킬 자료 읽기",
  loom_inspect: "Loom 정보 확인",
  loom_read: "Loom 결과 읽기",
  loom_eval: "Loom 결과 분석",
  read_file: "파일 읽기",
  write_file: "파일 쓰기",
  edit_file: "파일 수정",
  list_directory: "폴더 확인",
  create_directory: "폴더 만들기",
  move_path: "이동",
  copy_path: "복사",
  remove_path: "삭제",
  search_files: "파일 검색",
  run_command: "명령 실행",
  cmd_status: "명령 상태 확인",
  wait: "실행 대기",
  browser_run: "브라우저 조작",
};
function ToolCall({ step, scope }: { step: Step; scope: Selection }) {
  const [open, setOpen] = useState(false);
  return (
    <details
      className="tool-call"
      data-state={step.State}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>
        <ChevronDown aria-hidden />
        <span>{toolLabels[step.Tool] ?? step.Tool}</span>
        <code>{step.Details?.[0]?.Value}</code>
        <span className="tool-state">
          {step.Loom && <small>Loom</small>}
          {step.State === "running"
            ? "진행 중"
            : step.State === "done"
              ? "완료"
              : "미완료"}
        </span>
      </summary>
      <dl>
        <div>
          <dt>도구</dt>
          <dd>{step.Tool}</dd>
        </div>
        {step.Details?.map(({ Label, Value }) => (
          <div key={Label}>
            <dt>{Label}</dt>
            <dd>{Value}</dd>
          </div>
        ))}
        {step.Result && (
          <div>
            <dt>결과</dt>
            <dd>{step.Result}</dd>
          </div>
        )}
      </dl>
      {open && step.Loom && (
        <LoomPreview key={step.Loom} id={step.Loom} scope={scope} />
      )}
    </details>
  );
}

function QuestionHistory({ step, scope }: { step: Step; scope: Selection }) {
  const { Agent, Session } = scope;
  const id = step.ExchangeID;
  const [live, setLive] = useState<Exchange>();
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    if (!id) return;
    let current = true;
    void api<Exchange>("questionExchange", { Agent, Session, ID: id }).then(
      (pair) => { if (current) setLive(pair); },
      (e) => { if (current) setError(errorMessage(e)); },
    );
    return () => { current = false; };
  }, [Agent, Session, id, retry]);
  const pair = step.Exchange ?? live;
  if (!pair) {
    return error ? (
      <button className="error" title={error} onClick={() => setRetry(retry + 1)}>
        질문과 답변 다시 불러오기
      </button>
    ) : <small>질문과 답변을 불러오는 중…</small>;
  }
  return (
    <dl className="question-history">
      <div>
        <dt><MessageCircleQuestion aria-hidden />에이전트 질문</dt>
        <dd>{pair.Question}</dd>
      </div>
      <div>
        <dt><MessageCircle aria-hidden />내 답변</dt>
        <dd>{pair.Answer || <small>답변 없이 중단됨</small>}</dd>
      </div>
    </dl>
  );
}

function Steps({ steps, scope }: { steps?: Step[]; scope: Selection }) {
  if (!steps?.length) return null;
  const items = [];
  let start = 0;
  // A question separates the work done before and after the user's answer.
  for (let i = 0; i <= steps.length; i++) {
    const step = steps[i];
    if (step && step.Tool !== "ask_to_user") continue;
    if (i > start) {
      items.push(<WorkSteps key={start} steps={steps.slice(start, i)} scope={scope} />);
    }
    // The composer already shows the active question.
    if (step && step.State !== "running") {
      if (step.Exchange || step.ExchangeID) {
        items.push(
          <QuestionHistory key={step.ExchangeID ?? i} step={step} scope={scope} />,
        );
      } else {
        items.push(<small key={i}>질문을 전달하지 못했어요.</small>);
      }
    }
    start = i + 1;
  }
  return items;
}

function WorkSteps({ steps, scope }: { steps: Step[]; scope: Selection }) {
  const [expanded, setExpanded] = useState(false);
  const last = steps[steps.length - 1];
  const failures = steps.filter((s) => s.State === "failed").length;
  return (
    <details className="work-steps" onToggle={(e) => setExpanded(e.currentTarget.open)}>
      <summary>
        작업 과정 · {steps.length}단계
        {last.State === "running"
          ? " · " + (toolLabels[last.Tool] ?? last.Tool)
          : ""}
        {failures > 0 ? " · 미완료 " + failures + "건" : ""}
      </summary>
      {expanded && <ol>
        {steps.map((step, i) => (
          <li key={i}>
            <ToolCall step={step} scope={scope} />
          </li>
        ))}
      </ol>}
    </details>
  );
}

const MessageRow = memo(function MessageRow({ m, previousAssistant, name, scope }: {
  m: Message;
  previousAssistant: boolean;
  name: string;
  scope: Selection;
}) {
  return m.Role === "user" ? (
    <div className="bubble">
      {m.Attachments && <Attachments items={m.Attachments} />}
      {m.Text}
    </div>
  ) : (
    <article>
      <Steps steps={m.Steps} scope={scope} />
      {m.Submitted && previousAssistant && (
        <hr className="response-divider" aria-label="제출한 답변" />
      )}
      {m.Text && (
        <>
          <strong className="by">
            <span className="avatar">
              <Sparkle />
            </span>
            {name}
          </strong>
          <Answer text={m.Text} />
        </>
      )}
    </article>
  );
});

type ChatProps = {
  scope: Selection;
  view: View;
  status?: Status;
  alias: string;
  locked: boolean;
  act: (action: string, extra?: object) => void;
};
type Page = { Messages: Message[] | null; Earlier: number };
export const Chat = memo(function Chat({ view, scope, status, alias, locked, act }: ChatProps) {
  const scroll = useRef<HTMLDivElement>(null);
  const [report, setReport] = useState("");
  const stick = useRef(true);
  const [history, setHistory] = useState<{ base: number; lines: Message[]; cursor: number }>();
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useState("");
  const pendingPage = useRef(false);
  const anchor = useRef<number | null>(null);
  const old = history?.base === view.Earlier ? history : undefined;
  const cursor = old?.cursor ?? view.Earlier;
  async function loadOlder() {
    if (!cursor || pendingPage.current) return;
    pendingPage.current = true;
    setLoading(true);
    setFailure("");
    try {
      const page = await api<Page>("olderMessages", { ...scope, Offset: cursor });
      const el = scroll.current;
      if (!el) return;
      anchor.current = el.scrollHeight - el.scrollTop;
      setHistory({ base: view.Earlier, cursor: page.Earlier, lines: [...(page.Messages ?? []), ...(old?.lines ?? [])] });
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      pendingPage.current = false;
      setLoading(false);
    }
  }
  useLayoutEffect(() => {
    const el = scroll.current;
    if (el && anchor.current !== null) {
      if (old) el.scrollTop = el.scrollHeight - anchor.current;
      anchor.current = null;
    }
  }, [old, history]);
  const working =
    status?.Busy && ["send", "resume", "recover"].includes(status.Action);
  // Keep the same disclosure elements mounted as live steps become history.
  const prefix = old?.lines ?? [];
  const lines = [...prefix, ...(view.Messages ?? [])];
  if (working) {
    if (status.Text || status.Attachments?.length) lines.push({ Role: "user", Text: status.Text, Attachments: status.Attachments });
    let previous = lines.at(-1)?.Role === "tool" ? lines.pop() : undefined;
    for (const line of status.Lines ?? []) {
      lines.push(previous ? {
        ...line,
        Steps: [...(previous.Steps ?? []), ...(line.Steps ?? [])],
      } : line);
      previous = undefined;
    }
    if (previous || status.Steps?.length || status.Preview) {
      lines.push({
        Role: "assistant",
        Text: status.Preview,
        Steps: [...(previous?.Steps ?? []), ...(status.Steps ?? [])],
      });
    }
  }
  useLayoutEffect(() => {
    const el = scroll.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [view, working, status?.Preview, status?.Steps?.length, status?.Phase, status?.Lines?.length, status?.Prompt?.ID]);
  return (
    <div
      className="scroll"
      ref={scroll}
      onScroll={(e) => {
        const el = e.currentTarget;
        stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 90;
        if (el.scrollTop < 140 && !stick.current && !failure) void loadOlder();
      }}
    >
      <div className="thread" role="log">
        {cursor > 0 && (
          <div className="earlier">
            <button className="link" disabled={loading} onClick={() => void loadOlder()}>
              {loading ? "불러오는 중…" : "이전 대화 불러오기"}
            </button>
            {failure && <p role="alert">{failure}</p>}
          </div>
        )}
        {lines.map((m, i) => (
          <MessageRow
            key={i - prefix.length}
            m={m}
            previousAssistant={lines[i - 1]?.Role === "assistant"}
            name={view.Profile?.name || alias}
            scope={scope}
          />
        ))}
        {working && (!status.Prompt || status.Prompt.Tool) && (
          <div className="wait" role="status">
            <span className="avatar">
              <Sparkle />
            </span>
            {status.Prompt
              ? "승인을 기다리고 있어요"
              : status.Phase === "confirm"
                ? "답변 제출을 확인하고 있어요"
                : status.Phase === "compact"
                  ? "이전 대화를 요약하고 있어요"
                  : status.Phase === "recall"
                    ? "관련 기억과 스킬을 찾고 있어요"
                    : status.Phase === "tool"
                      ? "작업 중이에요"
                      : status.Phase === "index"
                        ? "대화를 색인하고 있어요"
                        : status.Preview
                          ? "답변을 작성하고 있어요"
                          : "답변을 준비하고 있어요"}
            <span className="dots" />
          </div>
        )}
        {view.Pending && !working && (
          <div className="pending">
            <b>중단된 요청이 있어요</b>
            <p>
              {view.Executing
                ? view.Executing +
                  " 실행 결과를 직접 확인해 알려 주세요. 중단된 호출을 자동으로 반복하지 않아요."
                : view.Objective ||
                  "이어서 진행하거나 요청을 취소할 수 있어요."}
            </p>
            <div className="row">
              <button
                className="outline"
                disabled={locked}
                onClick={() => act("cancel")}
              >
                요청 취소
              </button>
              {view.Executing && (
                <>
                  <input
                    aria-label="확인한 실행 결과"
                    placeholder="확인한 결과"
                    value={report}
                    onChange={(e) => setReport(e.target.value)}
                  />
                  <button
                    className="primary"
                    disabled={locked || !report.trim()}
                    onClick={() => act("recover", { Text: report })}
                  >
                    확인 후 계속
                  </button>
                </>
              )}
              {!view.Executing && (
                <button
                  className="primary"
                  disabled={locked}
                  onClick={() => act("resume")}
                >
                  이어서 진행
                </button>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
});
const autoSize = CSS.supports("field-sizing", "content");
function fitDraft(input: HTMLTextAreaElement) {
  input.style.height = "auto";
  input.style.height = input.scrollHeight + "px";
}

type ComposerProps = {
  files: File[];
  setFiles: (files: File[]) => void;
  sending: boolean;
  onError: (message: string) => void;
  model: string;
  project: string;
  open: (p: Panel) => void;
  locked: boolean;
  active: boolean;
  pending: boolean;
  draft: string;
  change: (v: string) => void;
  send: () => void;
  stop: () => void;
};
function ComposerInput({
  question = false,
  sending = false,
  active,
  pending,
  draft,
  change,
  send,
  ready,
}: Pick<ComposerProps, "active" | "pending" | "draft" | "change" | "send"> & {
  question?: boolean;
  sending?: boolean;
  ready: boolean;
}) {
  const input = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    if (!autoSize && input.current) fitDraft(input.current);
  }, [draft, active]);
  useEffect(() => {
    const el = input.current;
    if (!el || autoSize) return;
    // Reflow drafts when the window or sidebar changes the available width.
    let width = el.offsetWidth;
    let frame = 0;
    const observer = new ResizeObserver(() => {
      if (width === el.offsetWidth) return;
      width = el.offsetWidth;
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => fitDraft(el));
    });
    observer.observe(el);
    return () => {
      observer.disconnect();
      cancelAnimationFrame(frame);
    };
  }, []);
  return (
    <textarea
      ref={input}
      autoFocus={question}
      aria-label={question ? "답변" : "메시지"}
      aria-describedby={question ? "agent-question" : undefined}
      placeholder={
        question
          ? "답변을 입력하세요"
          : pending
            ? "중단된 요청을 먼저 확인하세요"
            : "메시지를 입력하세요"
      }
      rows={1}
      value={draft}
      disabled={pending || sending}
      onChange={(e) => change(e.target.value)}
      onKeyDown={(e) => {
        if (
          e.key === "Enter" &&
          !e.shiftKey &&
          !e.nativeEvent.isComposing &&
          e.keyCode !== 229
        ) {
          e.preventDefault();
          if (ready) send();
        }
      }}
    />
  );
}

type DraftComposerProps = Omit<ComposerProps, "draft" | "change"> & { drafts: Drafts; agent: string };
export function Composer({ drafts, agent, ...rest }: DraftComposerProps) {
  const draft = useSyncExternalStore(drafts.subscribe, () => drafts.get(agent));
  const props = { ...rest, draft, change: (text: string) => drafts.set(agent, text) };
  const { model, project, open, locked, pending, send, stop } = props;
  const { files, setFiles, sending, onError } = props;
  const picker = useRef<HTMLInputElement>(null);
  const ready = !locked && !pending && (!!draft.trim() || files.length > 0);
  function add(list: FileList | null) {
    if (!list?.length || locked || pending) return;
    const next = files.concat(Array.from(list));
    const images = next.filter((f) => f.type.startsWith("image/"));
    const total = (items: File[]) => items.reduce((n, f) => n + f.size, 0);
    if (next.length > 32 || total(next) > 64 * 1024 ** 2)
      return onError("첨부파일은 최대 32개, 합계 64 MiB까지 보낼 수 있어요.");
    if (images.length > 4 || total(images) > 8 * 1024 ** 2 || images.some((f) => f.size > 4 * 1024 ** 2))
      return onError("이미지는 최대 4장, 장당 4 MiB, 합계 8 MiB까지 보낼 수 있어요.");
    setFiles(next);
    onError("");
  }
  return (
    <div className="compose-wrap">
      <div
        className="composer"
        onDragOver={(e) => { if (e.dataTransfer.types.includes("Files")) e.preventDefault(); }}
        onDrop={(e) => {
          if (e.dataTransfer.files.length) {
            e.preventDefault();
            add(e.dataTransfer.files);
          }
        }}
        onPaste={(e) => {
          if (e.clipboardData.files.length) {
            e.preventDefault();
            add(e.clipboardData.files);
          }
        }}
      >
        <input type="file" hidden multiple accept={mediaAccept} ref={picker}
          onChange={(e) => { add(e.target.files); e.target.value = ""; }} />
        {!!files.length && <Uploads files={files} disabled={locked} remove={(at) => {
          setFiles(files.filter((_, i) => i !== at));
          onError("");
        }} />}
        <ComposerInput {...props} ready={ready} />
        <div className="toolbar">
          <button className="attach" aria-label="파일 첨부" title="이미지, 동영상, 오디오 첨부"
            disabled={locked || pending} onClick={() => picker.current?.click()}>
            <Paperclip />
          </button>
          <button
            title={project || "프로젝트 연결"}
            disabled={locked}
            onClick={() => open("project")}
          >
            <FolderPlus />
            <span>{project ? name(project) : "프로젝트 연결"}</span>
          </button>
          <i />
          <button
            disabled={locked}
            title={model || "모델 선택"}
            onClick={() => open("model")}
          >
            <span>
              {model.split("/").slice(1).join("/") || model || "모델 선택"}
            </span>
            <ChevronDown size={16} />
          </button>
          {sending ? (
            <button className="send" disabled aria-label="전송 중"><ArrowUp /></button>
          ) : locked ? (
            <button className="send" aria-label="중지" onClick={stop}>
              <Square size={16} fill="currentColor" />
            </button>
          ) : (
            <button
              className="send"
              aria-label="전송"
              disabled={!ready}
              onClick={send}
            >
              <ArrowUp />
            </button>
          )}
        </div>
      </div>
      <div className="helper">Enter로 전송 · Shift + Enter로 줄바꿈</div>
    </div>
  );
}

type PromptProps = {
  prompt: Prompt;
  respond: (a: string, v?: object) => Promise<boolean>;
};

export function Question({ prompt, respond, text, setText }: PromptProps & {
  text: string;
  setText: (value: string) => void;
}) {
  const [sent, setSent] = useState(false);
  const ready = !!text.trim() && !sent;
  async function answer() {
    if (!ready) return;
    setSent(true);
    // Keep this prompt locked until polling drops it or returns a new ID.
    if (!(await respond("answer", { Text: text }))) setSent(false);
  }
  return (
    <div className="compose-wrap">
      <div className="composer answering">
        <div className="inline-question">
          <MessageCircleQuestion aria-hidden="true" />
          <p id="agent-question" tabIndex={0}>{prompt.Question}</p>
        </div>
        <ComposerInput
          question
          active
          pending={sent}
          draft={text}
          change={setText}
          ready={ready}
          send={answer}
        />
        <div className="answer-actions">
          <button disabled={sent} onClick={() => void respond("stop")}>
            <Square size={14} fill="currentColor" /> 작업 중지
          </button>
          <button className="primary" disabled={!ready} onClick={answer}>
            답변 보내기 <ArrowUp />
          </button>
        </div>
      </div>
      <div className="helper">Enter로 전송 · Shift + Enter로 줄바꿈</div>
    </div>
  );
}

export function Approval({ prompt, respond, switchAgent }: PromptProps & {
  switchAgent: () => void;
}) {
  const [sent, setSent] = useState(false);
  async function answer(approved: boolean) {
    if (sent) return;
    setSent(true);
    if (!(await respond("answer", { Approved: approved }))) setSent(false);
  }
  return (
    <Dialog close={() => void respond("stop")}>
      <h2>작업 승인</h2>
      <p>
        {prompt.AutoGuard && "Auto Guard에서 자동 승인하지 않았어요. "}이
        작업을 한 번 허용할까요?
      </p>
      <strong>{prompt.Tool}</strong>
      <pre>{prompt.Arguments}</pre>
      <div className="row">
        <button className="link" disabled={sent} onClick={switchAgent}>
          에이전트 전환
        </button>
        <button
          className="outline"
          disabled={sent}
          onClick={() => void answer(false)}
        >
          거절
        </button>
        <button
          className="primary"
          disabled={sent}
          onClick={() => void answer(true)}
        >
          한 번 허용
        </button>
      </div>
    </Dialog>
  );
}
