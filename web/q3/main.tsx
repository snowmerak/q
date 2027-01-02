import { lazy, Suspense, useState, useRef, useEffect, useCallback, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { createDrafts } from "./drafts";
import { Usage } from "./usage";
import {
  ChartNoAxesColumn,
  Brain,
  ChevronDown,
  Folder,
  Menu,
  PanelRight,
  X,
} from "lucide-react";
import {
  api,
  blank,
  errorMessage,
  name,
  type Activity,
  type AgentModels,
  type Panel,
  type Selection,
  type Status,
  type Thread,
  type View,
} from "./api";
import { Sidebar, PanelContent, Dialog } from "./panels";
import { Approval, Chat, Composer, FirstAgent, Orb, Question } from "./chat";
import { SettingsPanel } from "./settings";
import { ContextRail } from "./context-rail";
import "./style.css";
import "./settings.css";
import "./context-rail.css";

const Statistics = lazy(async () => ({ default: (await import("./statistics")).Statistics }));

function initialRail() {
  try {
    const saved = localStorage.getItem("q3.contextRail");
    if (saved !== null) return saved === "open";
  } catch { /* Layout preferences are optional. */ }
  return window.matchMedia("(min-width: 1160px)").matches;
}

function App() {
  const [view, setView] = useState<View>();
  const [selection, setSelection] = useState<Selection>(blank);
  const [panel, setPanel] = useState<Panel>("");
  const [statistics, setStatistics] = useState(false);
  const [deleting, setDeleting] = useState<Thread>();
  const [status, setStatus] = useState<Status>();
  const [error, setError] = useState("");
  const [models, setModels] = useState<Record<string, string>>({});
  const model = models[selection.Agent] || "";
  function setModel(value: string) {
    setModels((old) => ({ ...old, [selection.Agent]: value }));
  }
  const delay = view?.IdleSeconds ?? 30;
  const revision = useRef(0);
  const [collapsed, setCollapsed] = useState(false);
  const [rail, setRail] = useState(initialRail);
  function toggleRail() {
    setRail(!rail);
    try {
      localStorage.setItem("q3.contextRail", rail ? "closed" : "open");
    } catch { /* Keep the in-memory choice. */ }
  }
  const [mobile, setMobile] = useState(false);
  const [sending, setSending] = useState(false);
  const [activity, setActivity] = useState<Activity>({});
  const [drafts] = useState(createDrafts);
  const hasDraft = useSyncExternalStore(drafts.subscribe, () => !!drafts.get(selection.Agent));
  const [uploads, setUploads] = useState<Record<string, File[]>>({});
  const files = uploads[selection.Agent] ?? [];
  function setFiles(value: File[]) {
    setUploads((old) => ({ ...old, [selection.Agent]: value }));
  }
  const [answers, setAnswers] = useState<Record<string, { id: string; text: string }>>({});
  const positions = useRef(new Map<string, Selection>());
  const switching = useRef(false);
  const serial = useRef(0);
  const submitted = useRef(new Map<string, { id: string; text: string; files: File[] }>());
  const refresh = useCallback(async (sel: Selection, restore = false) => {
    const id = ++serial.current;
    try {
      const v = await api<View>(restore ? "restore" : "view", { ...sel, Remember: true });
      if (id !== serial.current) return;
      const exists = !!v.SelectedSession;
      const inflight = v.Status.Busy && v.Status.Session;
      setSelection({
        Agent: v.Agent,
        Session: inflight || v.SelectedSession,
        Project: v.Project,
      });
      const sent = submitted.current.get(v.Agent);
      if (sent && !inflight && ((!exists && sel.Session) ||
          (v.Status.ID === sent.id && v.Status.RestoreDraft))) {
        drafts.set(v.Agent, [sent.text, drafts.get(v.Agent)].filter(Boolean).join("\n"));
        setUploads((old) => ({ ...old, [v.Agent]: sent.files }));
      }
      if (!inflight) submitted.current.delete(v.Agent);
      setView(v);
      if (revision.current !== v.Revision) {
        setModels({});
        revision.current = v.Revision;
      }
      setStatus(v.Status);
      if (switching.current && v.Status.Session === sel.Session) {
        setError(v.Status.Error || v.Status.Warning);
      }
    } catch (e) {
      if (id === serial.current) setError(errorMessage(e));
    }
  }, [drafts]);
  useEffect(() => {
    const init = window.setTimeout(() => void refresh(blank, true), 0);
    return () => window.clearTimeout(init);
  }, [refresh]);
  const busy = !!status?.Busy;
  const locked = sending || (busy && status?.Action !== "idle");
  const current = view?.Agents?.find((a) => a.ID === selection.Agent);
  const pollID = status?.ID;
  const multiple = (view?.Agents?.length ?? 0) > 1;
  useEffect(() => {
    if (!multiple) return;
    let live = true;
    let timer: number;
    async function update() {
      try {
        const next = await api<Activity>("activity");
        if (live) setActivity(next);
      } catch {
        // The selected conversation reports connection errors.
      }
      if (live) timer = window.setTimeout(update, 1500);
    }
    void update();
    return () => { live = false; window.clearTimeout(timer); };
  }, [multiple, panel, busy, selection.Agent]);
  useEffect(() => {
    if (!view || busy || sending || panel) return;
    let live = true;
    const timer = window.setInterval(async () => {
      try {
        const x = await api<{ Revision: number; BackgroundReview: string }>(
          "revision", { Agent: selection.Agent },
        );
        if (
          live && !switching.current &&
          (x.Revision !== revision.current ||
            (x.BackgroundReview && x.BackgroundReview !== status?.ID))
        )
          void refresh(selection);
      } catch {
        /* Normal requests show a connection error if the server is down. */
      }
    }, 2500);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [view, busy, sending, panel, refresh, selection, status?.ID]);
  useEffect(() => {
    if (!busy) return;
    let live = true,
      timer: number;
    async function poll() {
      try {
        const next = await api<Status>("status", { Agent: selection.Agent });
        if (!live) return;
        if (!next.Busy && !switching.current) {
          await refresh(selection);
          if (live && !switching.current) {
            setError(next.Error || next.Warning);
            if (!next.Error && ["index", "learn"].includes(next.Action))
              setPanel("memory");
          }
          return;
        }
        if (!switching.current) setStatus(next);
      } catch (e) {
        if (live) setError(errorMessage(e));
      }
      if (live)
        timer = window.setTimeout(
          poll,
          ["send", "resume", "recover", "compact"].includes(status?.Action ?? "")
            ? 110
            : 450,
        );
    }
    timer = window.setTimeout(poll, 110);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [pollID, busy, selection, refresh, status?.Action]);
  const start = useCallback(
    async (action: string, extra: object = {}, media: File[] = []) => {
      if (switching.current) return;
      const generation = serial.current;
      const idle = action === "idle";
      if (!idle) {
        setSending(true);
        setError("");
      }
      try {
        const next = await api<Status>(action, {
          ...selection,
          Model: model,
          ...extra,
        }, media);
        if (generation !== serial.current) return;
        setStatus(next);
        if (action === "send") {
          submitted.current.set(selection.Agent, {
            id: next.ID, text: String("Text" in extra ? extra.Text : ""), files: media,
          });
          setUploads((old) => ({ ...old, [selection.Agent]: [] }));
          setSelection((s) => ({ ...s, Session: next.Session }));
          drafts.set(selection.Agent, "");
        }
      } catch (e) {
        if (!idle) setError(errorMessage(e));
      } finally {
        if (!idle) setSending(false);
      }
    },
    [selection, model, drafts],
  );
  const lastIdle = useRef("");
  useEffect(() => {
    if (
      !delay ||
      !view?.CanLearn ||
      busy ||
      sending ||
      hasDraft || files.length ||
      panel ||
      !current
    )
      return;
    const marker =
      current.ID +
      "-" +
      view.Reviews +
      "-" +
      (view.Sessions?.length ?? 0) +
      "-" +
      (view.Messages?.length ?? 0);
    if (lastIdle.current === marker) return;
    const timer = window.setTimeout(() => {
      lastIdle.current = marker;
      void start("idle");
    }, delay * 1000);
    return () => window.clearTimeout(timer);
  }, [delay, view, current, busy, sending, hasDraft, files.length, panel, start]);
  function select(next: Partial<Selection>) {
    const other = next.Agent && next.Agent !== selection.Agent;
    if (switching.current || sending || (locked && !other)) return;
    setStatistics(false);
    setMobile(false);
    setPanel("");
    setError("");
    if (other && next.Agent) {
      positions.current.set(selection.Agent, selection);
      switching.current = true;
      void refresh(positions.current.get(next.Agent) ?? { ...blank, Agent: next.Agent })
        .finally(() => { switching.current = false; });
      return;
    }
    if (statistics && next.Session && next.Session === selection.Session) return;
    if (
      panel !== "project" &&
      !(panel === "agents" && selection.Agent === next.Agent)
    ) {
      drafts.set(selection.Agent, "");
      setFiles([]);
    }
    void refresh({ ...blank, Agent: selection.Agent, ...next });
  }
  async function saveName(id: string, text: string) {
    const saved = await api<{ Name: string }>("agentName", {
      Agent: id,
      Text: text,
    });
    setView((v) =>
      v?.Agent === id ? { ...v, Profile: { ...v.Profile, name: saved.Name } } : v,
    );
  }
  async function saveModels(id: string, models: AgentModels) {
    const saved = await api<AgentModels>("agentModels", {
      Agent: id,
      AgentModels: models,
    });
    setView((v) =>
      v?.Agents
        ? {
            ...v,
            Agents: v.Agents.map((a) =>
              a.ID === id ? { ...a, Models: saved } : a,
            ),
          }
        : v,
    );
    if (id === current?.ID && current.Models.Chat !== saved.Chat) setModel("");
  }
  async function agent(action: "create" | "rename", Text: string) {
    const r = await api<{ Agent: string }>(action, {
      Agent: selection.Agent,
      Text,
    });
    select(
      action === "rename"
        ? { ...selection, Agent: r.Agent }
        : { Agent: r.Agent },
    );
  }
  async function deleteAgent(id: string, alias: string) {
    await api("deleteAgent", { Agent: id, Text: alias, Approved: true });
    positions.current.delete(id);
    submitted.current.delete(id);
    drafts.set(id, "");
    setUploads((old) => ({ ...old, [id]: [] }));
    setAnswers((old) => { const next = { ...old }; delete next[id]; return next; });
    setModels((old) => { const next = { ...old }; delete next[id]; return next; });
    setActivity((old) => { const next = { ...old }; delete next[id]; return next; });
    setPanel("");
    setError("");
    setStatistics(false);
    await refresh(id === selection.Agent ? blank : selection);
  }
  async function respond(Action: string, fields: object = {}) {
    const generation = serial.current;
    setError("");
    try {
      await api(Action, {
        Agent: status?.Agent,
        ID: Action === "stop" ? status?.ID : status?.Prompt?.ID,
        ...fields,
      });
      const agent = status?.Agent;
      if (agent && status?.Prompt && !status.Prompt.Tool) {
        setAnswers((old) => {
          if (old[agent]?.id !== status.Prompt?.ID) return old;
          const next = { ...old };
          delete next[agent];
          return next;
        });
      }
      return true;
    } catch (e) {
      if (serial.current === generation) setError(errorMessage(e));
      return false;
    }
  }
  if (!view)
    return (
      <main className="loading">
        {error || "Q3를 여는 중…"}
        {error && (
          <button onClick={() => void refresh(blank, true)}>다시 연결</button>
        )}
      </main>
    );
  const project = selection.Project;
  const globalLocked = locked || Object.keys(activity).length > 0;
  const prompt = status?.Prompt;
  const question = prompt && !prompt.Tool ? prompt : null;
  const contextWindow =
    status?.Busy &&
    status.Agent === selection.Agent &&
    status.Session === selection.Session &&
    status.Window?.Limit
      ? status.Window
      : view.Window;
  const active = !!selection.Session || (busy && status?.Action === "send");
  const close = () => {
    setPanel("");
    setDeleting(undefined);
  };
  const showStatistics = () => {
    close();
    setMobile(false);
    setStatistics(true);
  };
  const showSidebar = () => {
    setCollapsed(false);
    if (rail && window.matchMedia("(min-width: 761px) and (max-width: 1079px)").matches)
      setRail(false);
    setMobile(window.matchMedia("(max-width: 760px)").matches);
  };
  return (
    <div
      data-theme={view.Theme || "system"}
      className={
        "shell" + (collapsed ? " collapsed" : "") + (mobile ? " mobile" : "")
      }
    >
      {mobile && (
        <button
          className="backdrop"
          aria-label="목록 닫기"
          onClick={() => setMobile(false)}
        />
      )}
      <Sidebar
        view={view}
        activity={activity}
        sending={sending}
        alias={current?.Alias}
        locked={locked}
        selected={statistics ? "" : selection.Session}
        statistics={statistics}
        showStatistics={showStatistics}
        remove={(thread) => {
          setDeleting(thread);
          setPanel("deleteSession");
        }}
        select={select}
        open={(p) => {
          setPanel(p);
          setMobile(false);
        }}
        collapse={() => {
          setCollapsed(true);
          setMobile(false);
        }}
      />
      {statistics && (
        <Suspense fallback={<main className="loading">통계를 여는 중…</main>}>
          <Statistics
            view={view}
            waiting={!!question}
            back={() => setStatistics(false)}
            menu={showSidebar}
          />
        </Suspense>
      )}
      <main className="workspace" hidden={statistics}>
        <header>
          <button
            className="icon menu"
            aria-label="대화 목록"
            onClick={showSidebar}
          >
            <Menu />
          </button>
          <button
            className="context"
            disabled={!current || locked}
            title={project || "일반 대화"}
            onClick={() => setPanel("project")}
          >
            <Folder />
            <span>{project ? name(project) : "일반 대화"}</span>
            <ChevronDown size={16} />
          </button>
          {busy && status?.Action === "deleteSession" && (
            <small role="status">대화 삭제 중</small>
          )}
          {busy &&
            status &&
            ["idle", "learn", "index", "compact"].includes(status.Action) && (
              <small role="status">
                {status.Action === "compact"
                  ? "압축 중"
                  : status.Action === "index"
                    ? "색인 중"
                    : "회고 중"}
              </small>
            )}
          {current && (
            <button
              className="metrics"
              title="사용량과 Loom 저장소"
              aria-label="사용량과 저장소"
              onClick={() => setPanel("usage")}
            >
              <ChartNoAxesColumn size={18} />
              <span>
                {contextWindow?.Limit
                  ? (contextWindow.Estimated ? "≈" : "") + Math.round(
                      (contextWindow.Used * 100) / contextWindow.Limit,
                    ) + "%"
                  : "사용량"}
              </span>
            </button>
          )}
          <button
            className="memory outline"
            aria-label="기억"
            disabled={!current}
            onClick={() => setPanel("memory")}
          >
            <Brain />
            기억
          </button>
          {current && (
            <button
              className="icon rail-toggle"
              aria-expanded={rail}
              aria-label={rail ? "컨텍스트 닫기" : "컨텍스트 열기"}
              title={rail ? "컨텍스트 닫기" : "컨텍스트 열기"}
              onClick={toggleRail}
            >
              <PanelRight />
            </button>
          )}
        </header>
        {!current ? (
          <FirstAgent create={(v) => agent("create", v)} />
        ) : (
          <section className={"stage" + (active ? " active" : " empty")}>
            {active ? (
              <Chat
                key={selection.Session}
                scope={selection}
                view={view}
                status={status}
                alias={current.Alias}
                locked={locked}
                act={start}
              />
            ) : (
              <div className="welcome">
                <Orb />
                <h1>어떤 이야기를 나눌까요?</h1>
              </div>
            )}
            {question ? (
              <Question
                key={question.ID}
                prompt={question}
                respond={respond}
                text={answers[selection.Agent]?.id === question.ID ? answers[selection.Agent].text : ""}
                setText={(text) => setAnswers((old) => ({
                  ...old, [selection.Agent]: { id: question.ID, text },
                }))}
              />
            ) : (
              <Composer
                model={model || current.Models.Chat || view.Model}
                project={project}
                open={setPanel}
                active={active}
                locked={locked}
                pending={view.Pending}
                drafts={drafts}
                agent={selection.Agent}
                stop={() => void respond("stop")}
                files={files}
                setFiles={setFiles}
                sending={sending}
                onError={setError}
                send={() => void start("send", { Text: drafts.get(selection.Agent) }, files)}
              />
            )}
          </section>
        )}
        {error && (
          <div className="error toast" role="alert">
            {error}
            <button
              className="icon"
              aria-label="닫기"
              onClick={() => setError("")}
            >
              <X />
            </button>
          </div>
        )}
      </main>
      {current && rail && !statistics && (
        <ContextRail
          key={selection.Agent + "/" + selection.Session + "/" + selection.Project}
          view={view}
          selection={selection}
          version={status?.ContextVersion}
          alias={current.Alias}
          close={toggleRail}
        />
      )}
      {panel && (!prompt?.Tool || panel === "agents") && (
        <Dialog key={panel} close={close}>
          {panel === "deleteSession" && deleting ? (
            <>
              <h2>대화를 삭제할까요?</h2>
              <strong>{deleting.Title}</strong>
              <p>{deleting.Project || "일반 대화"}</p>
              <p>
                대화 기록과 검색·회상에 쓰는 원문을 삭제하고, 이 대화의 남은
                회고를 취소해요. 이미 배운 이름, 호칭, 성격, 가치관과 등록한
                지식은 유지돼요.
              </p>
              {deleting.Pending && (
                <p>중단된 작업은 이어갈 수 없고, 실행한 작업은 그대로 남아요.</p>
              )}
              <p>삭제한 대화는 복구할 수 없어요.</p>
              <div className="row">
                <button className="outline" onClick={close}>
                  취소
                </button>
                <button
                  className="primary delete-thread"
                  disabled={locked}
                  onClick={() => {
                    close();
                    setMobile(false);
                    void start("deleteSession", { Session: deleting.ID });
                  }}
                >
                  대화 삭제
                </button>
              </div>
            </>
          ) : panel === "usage" ? (
            <Usage
              storageLocked={globalLocked}
              scope={selection}
              view={{ ...view, Window: contextWindow }}
              showStatistics={showStatistics}
              locked={locked}
              compact={() => {
                close();
                void start("compact");
              }}
            />
          ) : panel === "settings" ? (
            <SettingsPanel
              locked={globalLocked}
              models={view.Models}
              saved={() => refresh(selection)}
            />
          ) : (
            <PanelContent
              panel={panel}
              activity={activity}
              view={view}
              locked={locked}
              model={model}
              open={setPanel}
              select={select}
              agent={agent}
              deleteAgent={deleteAgent}
              saveName={saveName}
              saveModels={saveModels}
              setModel={setModel}
              close={close}
              start={start}
            />
          )}
        </Dialog>
      )}
      {prompt?.Tool && panel !== "agents" && (
        <Approval key={prompt.ID} prompt={prompt} respond={respond} switchAgent={() => setPanel("agents")} />
      )}
    </div>
  );
}

createRoot(document.getElementById("root")!).render(<App />);
