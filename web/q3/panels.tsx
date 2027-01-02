import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowLeftToLine,
  ChartColumn,
  Check,
  ChevronDown,
  ChevronRight,
  Folder,
  MessageCircle,
  Plus,
  Search,
  Settings,
  Sparkle,
  Trash2,
  X,
} from "lucide-react";
import {
  api,
  errorMessage,
  name,
  type Activity,
  type AgentModels,
  type Panel,
  type Thread,
  type View,
  type Selection,
} from "./api";

import { AgentModelPanel, ChatModelPanel } from "./models";

type Nav = {
  view: View;
  activity: Activity;
  locked: boolean;
  select: (s: Partial<Selection>) => void;
  open: (p: Panel) => void;
};
export function Sidebar({
  view,
  activity,
  sending,
  alias,
  locked,
  selected,
  select,
  open,
  collapse,
  statistics,
  showStatistics,
  remove,
}: Nav & {
  sending: boolean;
  alias?: string;
  selected: string;
  collapse: () => void;
  statistics: boolean;
  showStatistics: () => void;
  remove: (thread: Thread) => void;
}) {
  const [find, setFind] = useState(false);
  const [query, setQuery] = useState("");
  const others = Object.entries(activity).filter(([id]) => id !== view.Agent);
  const waiting = others.filter(([, item]) => item.Waiting).length;
  const items = (view.Sessions ?? []).filter(
    (s) =>
      !find ||
      (s.Title + " " + s.Project).toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <aside>
      <div className="brand">
        <b>Q3</b>
        <button className="icon" aria-label="목록 접기" onClick={collapse}>
          <ArrowLeftToLine />
        </button>
      </div>
      <button
        className="selector"
        disabled={sending || !alias}
        onClick={() => open("agents")}
      >
        <span className="avatar">
          <Sparkle />
        </span>
        <span>{alias || "에이전트 선택"}</span>
        {others.length > 0 && (
          <small className="agent-activity">
            {waiting ? "응답 대기 " + waiting : "작업 중 " + others.length}
          </small>
        )}
        <ChevronDown />
      </button>
      <button
        className="primary new"
        disabled={locked || !alias}
        onClick={() => select({})}
      >
        <Plus />새 대화
      </button>
      <div className="recent">
        <b>최근 대화</b>
        <button
          className="icon"
          aria-label="대화 검색"
          onClick={() => setFind(!find)}
        >
          {find ? <X /> : <Search />}
        </button>
      </div>
      {find && (
        <input
          autoFocus
          aria-label="대화 검색어"
          placeholder="제목 또는 프로젝트"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
      )}
      <nav>
        {items.map((t) => (
          <div key={t.ID} className="thread-row">
            <button
              disabled={locked}
              className={selected === t.ID ? "selected" : ""}
              title={t.Title + " " + t.Project}
              onClick={() => select({ Session: t.ID, Project: t.Project })}
            >
              {t.Project ? <Folder /> : <MessageCircle />}
              <span>{t.Title}</span>
              {t.Pending && <small>중단</small>}
            </button>
            <button
              className="remove-thread"
              disabled={locked}
              aria-label={t.Title + " 대화 삭제"}
              title="대화 삭제"
              onClick={() => remove(t)}
            >
              <Trash2 />
            </button>
          </div>
        ))}
        {!items.length && (
          <small>{find ? "검색 결과가 없어요" : "아직 대화가 없어요"}</small>
        )}
      </nav>
      <button
        className="stats-link"
        aria-current={statistics ? "page" : undefined}
        onClick={showStatistics}
      >
        <ChartColumn />
        사용 통계
      </button>
      <button className="settings" onClick={() => open("settings")}>
        <Settings />
        환경 설정
      </button>
    </aside>
  );
}
export function Dialog({
  children,
  close,
}: {
  children: ReactNode;
  close: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current!;
    d.showModal();
    return () => d.close();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-label="Q3"
      onCancel={(e) => {
        e.preventDefault();
        close();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget) close();
      }}
    >
      <div className="sheet">
        <button className="icon exit" aria-label="닫기" onClick={close}>
          <X />
        </button>
        {children}
      </div>
    </dialog>
  );
}
type PanelProps = Nav & {
  panel: Panel;
  model: string;
  deleteAgent: (id: string, alias: string) => Promise<void>;
  agent: (a: "create" | "rename", v: string) => Promise<void>;
  saveName: (id: string, name: string) => Promise<void>;
  saveModels: (id: string, models: AgentModels) => Promise<void>;
  setModel: (m: string) => void;
  close: () => void;
  start: (a: string, fields?: object) => Promise<void>;
};
const labels: Record<string, string> = {
  address: "나를 부르는 호칭",
  style: "대화 방식",
  relationship: "관계",
  preference: "선호",
};
function AgentName({
  value,
  locked,
  save,
}: {
  value: string;
  locked: boolean;
  save: (name: string) => Promise<void>;
}) {
  const [draft, setDraft] = useState(value);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const unchanged = draft.trim() === value;
  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault();
        if (locked || saving || unchanged || !draft.trim()) return;
        setSaving(true);
        try {
          await save(draft.trim());
        } catch (e) {
          setError(errorMessage(e));
        } finally {
          setSaving(false);
        }
      }}
    >
      <h3>
        <label htmlFor="agent-name">에이전트 이름</label>
      </h3>
      <div className="row">
        <input
          id="agent-name"
          autoComplete="off"
          placeholder="채팅으로 알려 줘도 돼요"
          value={draft}
          disabled={saving}
          onChange={(e) => {
            setDraft(e.target.value);
            setError("");
          }}
        />
        <button
          className="primary"
          disabled={locked || saving || unchanged || !draft.trim()}
        >
          {saving ? "저장 중" : unchanged && value ? "저장됨" : "저장"}
        </button>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </form>
  );
}

export function PanelContent({
  panel,
  activity,
  view: v,
  model,
  locked,
  agent,
  deleteAgent,
  saveName,
  saveModels,
  select,
  setModel,
  open,
  close,
  start,
}: PanelProps) {
  const current = v.Agents?.find((a) => a.ID === v.Agent);
  const [removing, remove] = useState("");
  const victim = v.Agents?.find((a) => a.ID === removing);
  const [editing, edit] = useState("");
  const target = v.Agents?.find((a) => a.ID === editing);
  const [rename, setRename] = useState(false);
  const [value, set] = useState(panel === "project" ? v.Project : "");
  const [kind, setKind] = useState("knowledge");
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  async function submit() {
    if (saving || !value.trim()) return;
    setSaving(true);
    try {
      if (panel === "agents")
        await agent(rename ? "rename" : "create", value.trim());
      if (panel === "project") {
        const p = await api<{ Path: string }>("project", {
          Project: value.trim(),
        });
        select({ Project: p.Path });
      }
      if (panel === "documents") {
        await start("index", { Text: value.trim(), Kind: kind });
        close();
      }
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  }
  async function pick() {
    try {
      const r = await api<{ Path: string }>("pick", {
        Directory: panel === "project",
      });
      if (r.Path) set(r.Path);
    } catch (e) {
      setError(errorMessage(e));
    }
  }
  const entry = (placeholder: string, action: string, choose = false) => (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <div className="row">
        <input
          autoFocus
          autoComplete="off"
          aria-label={placeholder}
          placeholder={placeholder}
          value={value}
          onChange={(e) => set(e.target.value)}
        />
        {choose && v.Native && (
          <button className="outline" type="button" onClick={() => void pick()}>
            찾아보기
          </button>
        )}
      </div>
      {error && <p className="error">{error}</p>}
      <button
        className="primary full"
        disabled={!value.trim() || saving || (locked && (panel !== "agents" || rename))}
      >
        {action}
      </button>
    </form>
  );
  const agentName = current && (
    <AgentName
      key={current.ID + ":" + (v.Profile.name || "")}
      value={v.Profile.name || ""}
      locked={locked}
      save={(name) => saveName(current.ID, name)}
    />
  );
  if (panel === "agents" && victim)
    return (
      <>
        <h2>에이전트를 삭제할까요?</h2>
        <strong>{victim.Alias}</strong>
        <p>이 에이전트의 모든 대화와 첨부파일, 기억과 가치관, 등록한 지식과 스킬, 사용 통계, Loom 자료를 삭제해요. 복구할 수 없어요.</p>
        <p>프로젝트 파일과 다른 에이전트는 유지돼요. 검색 서버에 남은 자료는 연결이 복구되면 다시 정리해요.</p>
        {error && <p className="error" role="alert">{error}</p>}
        <div className="row">
          <button className="outline" disabled={saving} onClick={() => { remove(""); setError(""); }}>취소</button>
          <button className="primary delete-thread" disabled={saving || !!activity[victim.ID] || (locked && victim.ID === v.Agent)}
            onClick={async () => {
              setSaving(true);
              try { await deleteAgent(victim.ID, victim.Alias); }
              catch (e) { setError(errorMessage(e)); setSaving(false); }
            }}>
            {saving ? "삭제 중…" : "에이전트 삭제"}
          </button>
        </div>
      </>
    );
  if (panel === "agents" && target)
    return (
      <AgentModelPanel
        key={target.ID}
        agent={target}
        view={v}
        locked={!!activity[target.ID] || (locked && target.ID === v.Agent)}
        back={() => edit("")}
        save={(models) => saveModels(target.ID, models)}
      />
    );
  if (panel === "agents")
    return (
      <>
        <h2>에이전트</h2>
        <div className="list">
          {v.Agents?.map((a) => (
            <div key={a.ID} className="agent-row">
              <button
                onClick={() =>
                  a.ID === v.Agent ? close() : select({ Agent: a.ID })
                }
              >
                <Sparkle />
                <span className="agent-alias">{a.Alias}</span>
                {activity[a.ID] && (
                  <small className="agent-activity">
                    {activity[a.ID].Waiting ? "응답 대기" :
                      activity[a.ID].Action === "idle" ? "회고 중" : "작업 중"}
                  </small>
                )}
                {a.ID === v.Agent && <Check />}
              </button>
              <button
                className="link"
                aria-label={a.Alias + " 기본 모델"}
                onClick={() => edit(a.ID)}
              >
                기본 모델
              </button>
              <button className="icon remove-thread" aria-label={a.Alias + " 에이전트 삭제"}
                title="에이전트 삭제" disabled={saving || !!activity[a.ID] || (locked && a.ID === v.Agent)}
                onClick={() => { remove(a.ID); setError(""); }}>
                <Trash2 size={16} />
              </button>
            </div>
          ))}
        </div>
        {agentName}
        <p>{current?.Alias}의 모든 대화와 프로젝트에서 쓰는 이름이에요.</p>
        <button
          className="link"
          onClick={() => {
            setRename(!rename);
            set(rename ? "" : current?.Alias || "");
          }}
        >
          {rename ? "새 에이전트 만들기" : "현재 별칭 바꾸기"}
        </button>
        <h3>{rename ? "별칭 변경" : "새 에이전트"}</h3>
        <p>별칭은 목록에서 에이전트를 구분하는 데만 써요.</p>
        {entry("별칭", rename ? "변경하기" : "만들기")}
      </>
    );
  if (panel === "project")
    return (
      <>
        <h2>대화 공간</h2>
        <p>
          폴더를 선택하면 해당 프로젝트에서 새 대화를 시작해요. 도구 호출 승인
          방식은 환경 설정의 도구 탭에서 바꿀 수 있어요.
        </p>
        <div className="list">
          <button onClick={() => select({})}>
            <MessageCircle />
            일반 대화
          </button>
          {[...new Set(v.Sessions?.map((s) => s.Project).filter(Boolean))].map(
            (p) => (
              <button title={p} key={p} onClick={() => set(p)}>
                <Folder />
                {name(p)}
                {p === value && <Check />}
              </button>
            ),
          )}
        </div>
        <h3>프로젝트 연결</h3>
        {entry("폴더의 전체 경로", "프로젝트에서 새 대화", true)}
      </>
    );
  const learned = Object.entries(v.Profile || {}).filter(([k]) => k !== "name");
  if (panel === "memory")
    return (
      <>
        <h2>기억</h2>
        <p>
          {current?.Alias} · {v.Project ? name(v.Project) : "일반 대화"}
        </p>
        {agentName}
        <h3>대화로 배운 것</h3>
        {learned.length ? (
          <dl>
            {learned.map(([k, v]) => (
              <div key={k}>
                <dt>{labels[k] || k}</dt>
                <dd>{v}</dd>
              </div>
            ))}
          </dl>
        ) : (
          <p>원하는 호칭이나 대화 방식을 채팅으로 알려 주세요.</p>
        )}
        {[
          ["persona", "나의 성격과 작업 방식"],
          ["relationship", "함께 일하는 방식"],
          ["value", "판단 원칙"],
        ].map(([kind, label]) => {
          const traits = v.Traits?.filter((t) => t.Kind === kind);
          if (!traits?.length) return null;
          return (
            <section key={kind}>
              <h3>{label}</h3>
              {traits.map((t) => (
                <div className="principle" key={t.ID}>
                  {t.Text}
                  <small className="trait-scope">
                    {t.Project ? "이 프로젝트" : "에이전트 공통"}
                  </small>
                  {!!t.Evidence?.length && (
                    <details className="evidence">
                      <summary>형성 근거 {t.Evidence.length}건</summary>
                      {t.Evidence.map((q, i) => (
                        <blockquote key={i}>{q}</blockquote>
                      ))}
                    </details>
                  )}
                </div>
              ))}
            </section>
          );
        })}
        {!v.Traits?.length && (
          <>
            <h3>성격과 판단 원칙</h3>
            <p>
              여러 대화에서 확인한 경험을 바탕으로 성격과 관계, 판단 원칙을
              조금씩 배워요.
            </p>
          </>
        )}
        {v.Compacted > 0 && (
          <p>
            이 대화의 앞부분은 요약해 참고하고 있어요. 원문은 대화에 남아
            있어요.
          </p>
        )}
        {!!v.Recall?.length && (
          <>
            <h3>최근 응답에 참고한 대화</h3>
            {v.Recall.map((ref) => {
              const source = v.Sessions?.find(
                (s) => s.ID === ref.Source.split("/")[0],
              );
              return (
                <div key={ref.ID} className="principle">
                  <p>{ref.Text}</p>
                  {source && (
                    <button
                      className="link"
                      disabled={locked}
                      onClick={() =>
                        select({ Session: source.ID, Project: source.Project })
                      }
                    >
                      {source.Title}
                      <ChevronRight />
                    </button>
                  )}
                </div>
              );
            })}
          </>
        )}
        <h3>회고</h3>
        <p>
          {v.Reviews}회 처리
          {v.LastReview === "partial" ? " · 마지막 회고 일부 처리" : ""} ·{" "}
          {v.CanLearn ? "회고할 대화가 있어요" : "지금 회고할 대화가 없어요"}
        </p>
        <button
          className="primary full"
          disabled={locked || !v.CanLearn}
          onClick={() => {
            void start("learn");
            close();
          }}
        >
          지금 회고하기
        </button>
        <button className="link full" onClick={() => open("documents")}>
          지식 {v.Knowledge}개 · 스킬 {v.Skills}개 관리
          <ChevronRight />
        </button>
      </>
    );
  if (panel === "documents")
    return (
      <>
        <h2>지식과 스킬 등록</h2>
        <p>
          {v.Project ? name(v.Project) : "에이전트 공통"} 범위에 등록해요.
          원문은 검색 서버와 활성화된 임베딩 공급자로 전송돼요.
        </p>
        {v.Search ? (
          <>
            <select value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="knowledge">지식 문서</option>
              <option value="skill">스킬 (SKILL.md)</option>
            </select>
            {entry("텍스트 파일의 전체 경로", "등록하기", true)}
          </>
        ) : (
          <p>
            <button className="link" onClick={() => open("settings")}>
              환경 설정에서 검색 서버 연결하기
            </button>
          </p>
        )}
      </>
    );
  if (panel === "model")
    return (
      <ChatModelPanel
        revision={v.Revision}
        models={v.Models}
        model={model}
        defaultModel={current?.Models.Chat || v.Model}
        apply={(m) => {
          setModel(m);
          close();
        }}
      />
    );
  return null;
}
