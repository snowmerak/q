import { lazy, memo, Suspense, useEffect, useRef, useState } from "react";
import {
  ArrowUp,
  ChevronDown,
  FolderPlus,
  Square,
  Sparkle,
} from "lucide-react";
import Markdown, { type Components } from "react-markdown";
import breaks from "remark-breaks";
import gfm from "remark-gfm";
import {
  errorMessage,
  name,
  type View,
  type Step,
  type Selection,
  type Status,
  type Panel,
  type Prompt,
} from "./api";
import { Dialog } from "./panels";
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
  memory_set_active_work: "작업 기록",
  memory_complete_work: "작업 결과 기록",
  memory_record_fact: "확인한 사실 기록",
  memory_checkpoint: "작업 기억 확정",
  ask_to_user: "사용자에게 질문",
  search_archive: "기록 검색",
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

function Steps({ steps, scope }: { steps?: Step[]; scope: Selection }) {
  if (!steps?.length) return null;
  const last = steps[steps.length - 1];
  const failures = steps.filter((s) => s.State === "failed").length;
  return (
    <details className="work-steps">
      <summary>
        작업 과정 · {steps.length}단계
        {last.State === "running"
          ? " · " + (toolLabels[last.Tool] ?? last.Tool)
          : ""}
        {failures > 0 ? " · 미완료 " + failures + "건" : ""}
      </summary>
      <ol>
        {steps.map((step, i) => (
          <li key={i}>
            <ToolCall step={step} scope={scope} />
          </li>
        ))}
      </ol>
    </details>
  );
}

type ChatProps = {
  scope: Selection;
  view: View;
  status?: Status;
  alias: string;
  locked: boolean;
  act: (action: string, extra?: object) => void;
};
export function Chat({ view, scope, status, alias, locked, act }: ChatProps) {
  const scroll = useRef<HTMLDivElement>(null);
  const [report, setReport] = useState("");
  const stick = useRef(true);
  const working =
    status?.Busy && ["send", "resume", "recover"].includes(status.Action);
  // Keep the same disclosure elements mounted as live steps become history.
  const lines = [...(view.Messages ?? [])];
  if (working) {
    if (status.Text) lines.push({ Role: "user", Text: status.Text });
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
  useEffect(() => {
    const el = scroll.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [view, working, status?.Preview, status?.Steps?.length, status?.Phase, status?.Lines?.length]);
  return (
    <div
      className="scroll"
      ref={scroll}
      onScroll={(e) => {
        const el = e.currentTarget;
        stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 90;
      }}
    >
      <div className="thread" role="log">
        {lines.map((m, i) =>
          m.Role === "user" ? (
            <div className="bubble" key={i}>
              {m.Text}
            </div>
          ) : (
            <article key={i}>
              <Steps steps={m.Steps} scope={scope} />
              {m.Submitted && lines[i - 1]?.Role === "assistant" && (
                <hr className="response-divider" aria-label="제출한 답변" />
              )}
              {m.Text && (
                <>
                  <strong className="by">
                    <span className="avatar">
                      <Sparkle />
                    </span>
                    {view.Profile?.name || alias}
                  </strong>
                  <Answer text={m.Text} />
                </>
              )}
            </article>
          ),
        )}
        {working && (
          <div className="wait" role="status">
            <span className="avatar">
              <Sparkle />
            </span>
            {status.Prompt
              ? "답변을 기다리고 있어요"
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
}
function fitDraft(input: HTMLTextAreaElement) {
  input.style.height = "auto";
  input.style.height = input.scrollHeight + "px";
}

type ComposerProps = {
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
export function Composer({
  model,
  project,
  open,
  locked,
  active,
  pending,
  draft,
  change,
  send,
  stop,
}: ComposerProps) {
  const input = useRef<HTMLTextAreaElement>(null);
  const ready = !locked && !pending && !!draft.trim();
  useEffect(() => {
    if (input.current) fitDraft(input.current);
  }, [draft, active]);
  useEffect(() => {
    const el = input.current;
    if (!el) return;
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
    <div className="compose-wrap">
      <div className="composer">
        <textarea
          ref={input}
          aria-label="메시지"
          placeholder={
            pending ? "중단된 요청을 먼저 확인하세요" : "메시지를 입력하세요"
          }
          rows={1}
          value={draft}
          disabled={pending}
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
        <div className="toolbar">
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
          {locked ? (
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

export function Question({
  prompt,
  respond,
}: {
  prompt: Prompt;
  respond: (a: string, v?: object) => Promise<void>;
}) {
  const [text, setText] = useState("");
  const [sent, setSent] = useState(false);
  async function answer(approved = false) {
    if (sent) return;
    setSent(true);
    try {
      await respond("answer", { Approved: approved, Text: text });
    } finally {
      setSent(false);
    }
  }
  return (
    <Dialog close={() => void respond("stop")}>
      <h2>{prompt.Tool ? "작업 승인" : "추가 질문"}</h2>
      {prompt.Tool ? (
        <>
          <p>
            {prompt.AutoGuard && "Auto Guard에서 자동 승인하지 않았어요. "}이
            작업을 한 번 허용할까요?
          </p>
          <strong>{prompt.Tool}</strong>
          <pre>{prompt.Arguments}</pre>
          <div className="row">
            <button
              className="outline"
              disabled={sent}
              onClick={() => void answer()}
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
        </>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void answer();
          }}
        >
          <p>{prompt.Question}</p>
          <input
            autoFocus
            placeholder="답변을 입력하세요"
            value={text}
            onChange={(e) => setText(e.target.value)}
          />
          <button className="primary full" disabled={!text.trim() || sent}>
            답변 보내기
          </button>
        </form>
      )}
    </Dialog>
  );
}
