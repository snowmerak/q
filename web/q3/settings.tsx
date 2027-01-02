import { useEffect, useState, type ReactNode } from "react";
import {
  Check,
  Copy,
  Plus,
  RotateCw,
  Trash2,
  Monitor,
  Moon,
  Sun,
} from "lucide-react";
import { api, errorMessage, type LoomGC, type Theme } from "./api";

import {
  CatalogStatus,
  DirectPicker,
  ModelPicker,
  fallbackModels,
  upstream,
  useCatalog,
} from "./models";

type Provider = {
  ACPCommand?: string;
  ACPCwd?: string;
  ACPMode?: string;
  ACPModel?: string;
  ACPPolicy?: string;
  ACPArgs?: string[] | null;
  Original?: string;
  ID: string;
  Type: string;
  Kind: string;
  Enabled: boolean;
  Prefix: string;
  URL: string;
  Filter: string;
  KeyEnv: string;
  Models: string[] | null;
  ContextLengths?: Record<string, number>;
};
type Judge = {
  id: string;
  protocol: string;
  label?: string;
  base_url: string;
  api_key_env?: string;
  model_filter_regex?: string;
  timeout_ms?: number;
};
type JudgeModel = {
  id: string;
  provider_id: string;
  model: string;
  label?: string;
  context_window?: number;
};
type MCPServer = {
  id: string;
  transport: string;
  enabled: boolean;
  url?: string;
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  auth?: {
    type: string;
    source?: string;
    token_env?: string;
    username_env?: string;
    password_env?: string;
    issuer?: string;
    client_id?: string;
  };
};
type MCPStatus = {
  Busy: boolean;
  Error?: string;
  Servers?: { id: string; state: string; tools: number; error?: string }[];
};
type Config = {
  TrayAvailable: boolean;
  StartAtLogin?: boolean;
  SetStartAtLogin?: boolean;
  LoginError?: string;
  MCP: MCPServer[] | null;
  LoomMaxArtifactBytes: number;
  LoomMaxStoreBytes: number;
  LoomGC: LoomGC;
  Revision: number;
  Running: boolean;
  ConfigError: string;
  ListenError: string;
  Overrides: string[] | null;
  Roles: {
    chat_model?: string;
    memory_model?: string;
    chat_reasoning_effort?: string;
    memory_reasoning_effort?: string;
    recall_planner_model?: string;
  };
  Providers: Provider[];
  Decisions: {
    providers: Judge[] | null;
    models: JudgeModel[] | null;
    default_model_id?: string;
  };
  Embedding: {
    enabled: boolean;
    provider_id?: string;
    base_url?: string;
    api_key_env?: string;
    model?: string;
    dimensions?: number;
    timeout_ms?: number;
    query_prefix?: string;
    document_prefix?: string;
    revision?: string;
  };
  Search: {
    tool_approval?: "request" | "auto" | "always";
    driver?: string;
    url?: string;
    index?: string;
    garu_dir?: string;
    token_env?: string;
    idle_seconds: number;
    auto_skills: boolean;
    theme?: Theme;
    quit_on_close?: boolean;
  };
  Gateway: {
    enabled: boolean;
    listen_ip: string;
    port: number;
    no_auth: boolean;
  };
  Keys: string[];
  Remove: string[] | null;
  Generate: boolean;
  IssuedKey?: string;
  BrowserDriver: string;
  BrowserEnabled: boolean;
};
const tabs = [
  "일반",
  "LLM 공급자",
  "Decisions",
  "임베딩과 검색",
  "게이트웨이",
  "도구",
];
const types = [
  "openai-compatible",
  "openrouter",
  "anthropic",
  "gemini",
  "codex",
  "codex-app-server",
  "chatgpt",
  "grok",
  "xai",
  "acp",
];
function field(
  label: string,
  value: string | undefined,
  change: (v: string) => void,
  hint = "",
) {
  return (
    <label>
      {label}
      <input
        autoComplete="off"
        placeholder={hint}
        value={value ?? ""}
        onChange={(e) => change(e.target.value)}
      />
    </label>
  );
}
function number(
  label: string,
  value: number | undefined,
  change: (v: number) => void,
) {
  return (
    <label>
      {label}
      <input
        type="number"
        min={0}
        value={value ?? ""}
        onChange={(e) => change(Number(e.target.value))}
      />
    </label>
  );
}
function toggle(label: string, value: boolean, change: (v: boolean) => void) {
  return (
    <label className="check">
      <input
        type="checkbox"
        checked={value}
        onChange={(e) => change(e.target.checked)}
      />
      {label}
    </label>
  );
}
function select(
  label: string,
  value: string | undefined,
  items: string[],
  change: (v: string) => void,
  empty?: string,
) {
  return (
    <label>
      {label}
      <select value={value ?? ""} onChange={(e) => change(e.target.value)}>
        {empty && <option value="">{empty}</option>}
        {value && !items.includes(value) && (
          <option value={value}>{value} (현재 선택)</option>
        )}
        {items.map((x) => (
          <option key={x} value={x}>
            {x}
          </option>
        ))}
      </select>
    </label>
  );
}
function collection<T>(
  items: T[],
  update: (v: T[]) => void,
  title: string,
  empty: T,
  name: (v: T) => string,
  fields: (v: T, patch: (x: Partial<T>) => void) => ReactNode,
) {
  return (
    <div className="records">
      {items.map((v, i) => (
        <details
          key={i}
          ref={(el) => {
            if (el && !name(v)) el.open = true;
          }}
        >
          <summary>{name(v) || "새 " + title}</summary>
          <div className="form-grid">
            {fields(v, (x) =>
              update(items.map((old, k) => (i === k ? { ...old, ...x } : old))),
            )}
          </div>
          <button
            className="danger"
            onClick={() => update(items.filter((_, k) => k !== i))}
          >
            <Trash2 />
            {title} 삭제
          </button>
        </details>
      ))}
      <button className="outline" onClick={() => update([...items, empty])}>
        <Plus />
        {title} 추가
      </button>
    </div>
  );
}

const maxContextLength = 2_147_483_647;

function ModelContext({
  provider,
  catalog,
  change,
}: {
  provider: Provider;
  catalog: ReturnType<typeof useCatalog>;
  change: (lengths: Record<string, number>) => void;
}) {
  const [selected, selectModel] = useState("");
  const id = provider.Original || provider.ID;
  const lengths = provider.ContextLengths ?? {};
  const listed = catalog.data?.Models.filter((m) => m.Provider === id) ?? [];
  const choices = [
    ...upstream(listed, id),
    ...[...(provider.Models ?? []), ...Object.keys(lengths)].map((model) => ({
      ID: model,
      Model: model,
      Provider: id,
    })),
  ];
  const model = selected.trim();
  const route = listed.find((m) => m.Model === model);
  const detected = route && catalog.data?.ContextLengths[route.ID];
  const manual = Object.hasOwn(lengths, model) ? lengths[model] : undefined;
  function update(value: string) {
    const next = { ...lengths, [model]: Number(value) };
    if (!value) delete next[model];
    change(next);
  }
  return (
    <div className="model-context">
      <ModelPicker
        label="모델별 컨텍스트 길이"
        empty="모델 선택"
        single
        choices={choices}
        value={selected}
        change={selectModel}
        loading={catalog.loading}
      />
      {model && (
        <>
          <div className="row">
            <label>
              컨텍스트 길이 (토큰)
              <input
                type="number"
                min={1}
                step={1}
                max={maxContextLength}
                placeholder={
                  detected ? "자동 · " + detected.toLocaleString() : "자동"
                }
                value={manual ?? ""}
                onChange={(e) => update(e.target.value)}
              />
            </label>
            <button
              type="button"
              className="outline"
              disabled={manual === undefined}
              onClick={() => update("")}
            >
              자동으로 복원
            </button>
          </div>
          <small>
            {detected
              ? "자동 감지 " + detected.toLocaleString() + "토큰"
              : "자동 감지값이 없으면 대화 16,384 · 회고 8,192토큰"}
            {manual !== undefined &&
              (detected && manual > detected
                ? " · 지정한 길이가 감지값보다 커서 요청이 거절될 수 있어요."
                : " · 직접 지정한 값을 우선 사용해요.")}
          </small>
        </>
      )}
    </div>
  );
}

type Props = { locked: boolean; models: string[]; saved: () => Promise<void> };
export function SettingsPanel({ locked, models, saved }: Props) {
  const [config, set] = useState<Config>();
  const [tab, choose] = useState(0);
  const [busy, wait] = useState(false);
  const [message, notify] = useState("");
  const [error, fail] = useState("");
  const [dirty, mark] = useState(false);
  const [address, show] = useState("");
  const [key, issue] = useState("");
  const catalog = useCatalog(config?.Revision);
  const [storedEmbedding, rememberEmbedding] = useState<Config["Embedding"]>();
  function accept(c: Config) {
    set({ ...c, IssuedKey: undefined });
    rememberEmbedding(c.Embedding);
    mark(false);
    issue(c.IssuedKey ?? "");
    show(
      c.Running
        ? "http://" +
            (c.Gateway.listen_ip.includes(":")
              ? "[" + c.Gateway.listen_ip + "]"
              : c.Gateway.listen_ip) +
            ":" +
            c.Gateway.port +
            "/v1"
        : "",
    );
  }
  useEffect(() => {
    let live = true;
    api<Config>("settings")
      .then((c) => {
        if (live) accept(c);
      })
      .catch((e) => {
        if (live) fail(errorMessage(e));
      });
    return () => {
      live = false;
    };
  }, []);
  useEffect(() => {
    if (!config || busy || key) return;
    let live = true;
    const id = window.setInterval(async () => {
      try {
        const v = await api<{
          Revision: number;
          Error: string;
          Listener: string;
        }>("revision");
        if (!live) return;
        if (
          v.Revision === config.Revision &&
          v.Error === config.ConfigError &&
          v.Listener === config.ListenError
        )
          return;
        if (dirty) {
          fail("설정 파일이 바뀌었습니다. 다시 불러온 뒤 수정해 주세요.");
          return;
        }
        const next = await api<Config>("settings");
        if (live) {
          accept(next);
          notify("설정 파일의 변경을 반영했어요");
        }
      } catch (e) {
        if (live) fail(errorMessage(e));
      }
    }, 2200);
    return () => {
      live = false;
      window.clearInterval(id);
    };
  }, [config, busy, dirty, key]);
  async function run(action: "configure" | "probe" | "settings") {
    if (busy) return;
    wait(true);
    notify("");
    fail("");
    try {
      if (action === "probe") {
        const result = await api<{ Index: string }>("probe", {
          Settings: config,
        });
        notify("검색 질의 성공 · " + result.Index);
      } else {
        const next = await api<Config>(
          action,
          action === "configure" ? { Settings: config } : {},
        );
        accept(next);
        await saved();
        notify(
          action === "configure"
            ? "저장하고 적용했어요"
            : "최신 설정을 불러왔어요",
        );
      }
    } catch (e) {
      fail(errorMessage(e));
    } finally {
      wait(false);
    }
  }
  if (!config)
    return (
      <>
        <h2>환경 설정</h2>
        <p>{error || "설정을 불러오는 중…"}</p>
        {error && (
          <button onClick={() => void run("settings")}>다시 불러오기</button>
        )}
      </>
    );
  const c = config;
  const patch = (v: Partial<Config>) => {
    set({ ...c, ...v });
    mark(true);
    notify("");
    fail("");
  };
  const { Search: s, Embedding: e, Gateway: g, Decisions: d, Roles: r } = c;
  const search = (v: Partial<typeof s>) => patch({ Search: { ...s, ...v } });
  const embed = (v: Partial<typeof e>) => patch({ Embedding: { ...e, ...v } });
  const gateway = (v: Partial<typeof g>) => patch({ Gateway: { ...g, ...v } });
  const roles = (v: Partial<typeof r>) => patch({ Roles: { ...r, ...v } });
  const decisions = (v: Partial<typeof d>) =>
    patch({ Decisions: { ...d, ...v } });
  const judges = d.providers ?? [];
  const aliases = d.models ?? [];
  const llms = catalog.data?.Models ?? fallbackModels(models);
  const decisionChoices = [
    ...(catalog.data?.Judges ?? []),
    ...aliases
      .filter((a) => a.id)
      .map((a) => ({ ID: a.id, Provider: a.provider_id, Model: a.model })),
  ];
  const removed = c.Remove ?? [];
  const invalidContext = c.Providers.some((p) =>
    Object.values(p.ContextLengths ?? {}).some(
      (n) => !Number.isInteger(n) || n < 1 || n > maxContextLength,
    ),
  );
  const errorText = invalidContext
    ? "LLM 공급자의 컨텍스트 길이는 양의 정수로 입력하거나 비워 주세요."
    : error || c.ConfigError || c.ListenError;
  return (
    <div className="preferences" data-theme={s.theme || "system"}>
      <h2>환경 설정</h2>
      <div className="tabs">
        {tabs.map((x, i) => (
          <button key={x} aria-pressed={tab === i} onClick={() => choose(i)}>
            {x}
          </button>
        ))}
      </div>
      <fieldset key={tab} disabled={busy}>
        {tab === 0 && (
          <>
            <h3 id="theme-title">화면 테마</h3>
            <div
              className="theme-options"
              role="group"
              aria-labelledby="theme-title"
            >
              {(
                [
                  ["system", "시스템", Monitor],
                  ["light", "라이트", Sun],
                  ["dark", "다크", Moon],
                ] as const
              ).map(([value, label, Icon]) => (
                <button
                  type="button"
                  key={value}
                  aria-pressed={(s.theme || "system") === value}
                  onClick={() => search({ theme: value })}
                >
                  <Icon aria-hidden="true" />
                  {label}
                </button>
              ))}
            </div>
            <CatalogStatus catalog={catalog} />
            <h3>기본 모델</h3>
            <ModelPicker
              label="대화 모델"
              choices={llms}
              value={r.chat_model}
              loading={catalog.loading}
              change={(x) => roles({ chat_model: x })}
            />
            <ModelPicker
              label="회고 모델"
              empty="대화 모델 사용"
              choices={llms}
              value={r.memory_model}
              loading={catalog.loading}
              change={(x) => roles({ memory_model: x })}
            />
            <div className="form-grid">
              {field(
                "대화 추론 강도",
                r.chat_reasoning_effort,
                (x) => roles({ chat_reasoning_effort: x }),
                "공급자 기본값",
              )}
              {field(
                "회고 추론 강도",
                r.memory_reasoning_effort,
                (x) => roles({ memory_reasoning_effort: x }),
                "공급자 기본값",
              )}
            </div>
            {c.TrayAvailable && (
              <>
                <h3>백그라운드 실행</h3>
                {c.StartAtLogin !== undefined && (
                  <>
                    {toggle(
                      "Windows 로그인 시 Q3 자동 시작",
                      c.SetStartAtLogin ?? c.StartAtLogin,
                      (x) =>
                        patch({
                          SetStartAtLogin: x === c.StartAtLogin ? undefined : x,
                        }),
                    )}
                    <p>
                      현재 사용자가 로그인하면 창을 열지 않고 트레이에서
                      시작해요.
                    </p>
                  </>
                )}
                {c.LoginError && <p className="error">{c.LoginError}</p>}
                {toggle("창을 닫아도 Q3 계속 실행", !s.quit_on_close, (x) =>
                  search({ quit_on_close: !x }),
                )}
                <p>
                  작업과 유휴 회고, 게이트웨이가 계속 실행됩니다. 완전히
                  종료하려면 트레이 메뉴에서 Q3 종료를 선택하세요.
                </p>
              </>
            )}
            <h3>유휴 회고</h3>
            {number(
              "대기 시간(초) · 0이면 자동 회고 끄기",
              s.idle_seconds,
              (x) => search({ idle_seconds: x }),
            )}
            <h3>프로젝트 도구</h3>
            {toggle("스킬 폴더 자동 탐색", s.auto_skills, (x) =>
              search({ auto_skills: x }),
            )}
            <p>
              검색 서버가 연결되면 대화할 때마다 ~/.agents/skills와 Q3 데이터
              폴더의 skills를 확인해요. 프로젝트에서는 Git 루트와 작업 폴더의
              .agents/skills, 작업 폴더의 .q3/skills도 확인해요. 각 스킬의
              SKILL.md 원문은 검색·임베딩 서버에 전송하며 참조 파일은 요청할
              때만 읽어요.
            </p>
            <div className="form-grid">
              {toggle("브라우저 제어", c.BrowserEnabled, (x) =>
                patch({ BrowserEnabled: x }),
              )}
              {select(
                "기본 드라이버",
                c.BrowserDriver,
                ["cdp-q-driver", "ego-browser"],
                (x) => patch({ BrowserDriver: x }),
                "자동",
              )}
            </div>
          </>
        )}
        {tab === 1 && (
          <>
            <h3>LLM 공급자</h3>
            <CatalogStatus catalog={catalog} />
            <p>
              모델은 접두사/모델명으로 선택해요. 인증에는 API 키를 담은 환경
              변수의 이름을 입력하세요.
            </p>
            {collection(
              c.Providers,
              (v) => patch({ Providers: v }),
              "공급자",
              {
                ID: "",
                Prefix: "",
                URL: "",
                Kind: "",
                Type: "openai-compatible",
                Filter: "",
                Models: [],
                Enabled: true,
                KeyEnv: "",
              },
              (p) =>
                p.ID
                  ? p.ID + " · " + p.Type + (p.Enabled ? "" : " · 꺼짐")
                  : "",
              (p, edit) => (
                <>
                  {field("공급자 ID", p.ID, (x) => edit({ ID: x }))}
                  {select("유형", p.Type, types, (x) =>
                    edit({ Type: x, Kind: "" }),
                  )}
                  {field(
                    "모델 접두사",
                    p.Prefix,
                    (x) => edit({ Prefix: x }),
                    p.ID,
                  )}
                  {p.Type === "acp" ? (
                    <>
                      <p>
                        저장 후 모델 목록을 조회하면 이 컴퓨터에서 실행됩니다.
                        신뢰하는 프로그램만 등록하세요. 외부 에이전트가 요청한
                        권한만 Q3에서 제어할 수 있어요.
                      </p>
                      {field(
                        "실행 명령",
                        p.ACPCommand,
                        (x) => edit({ ACPCommand: x }),
                        "실행 파일 경로",
                      )}
                      <label>
                        인자 · 한 줄에 하나
                        <textarea
                          value={(p.ACPArgs ?? []).join("\n")}
                          onChange={(e) =>
                            edit({
                              ACPArgs: e.target.value
                                ? e.target.value.split("\n")
                                : [],
                            })
                          }
                        />
                      </label>
                      {field(
                        "일반 대화 작업 폴더",
                        p.ACPCwd,
                        (x) => edit({ ACPCwd: x }),
                        "기본값은 임시 폴더",
                      )}
                      {field("기본 모델 ID", p.ACPModel, (x) =>
                        edit({ ACPModel: x }),
                      )}
                      {field("ACP 모드", p.ACPMode, (x) =>
                        edit({ ACPMode: x }),
                      )}
                      <label>
                        권한 요청
                        <select
                          value={p.ACPPolicy || "inherit"}
                          onChange={(e) => edit({ ACPPolicy: e.target.value })}
                        >
                          <option value="inherit">도구 승인 설정 따르기</option>
                          <option value="reject">거절</option>
                          {p.ACPPolicy === "allow" && (
                            <option value="allow">항상 허용 · 파일 설정</option>
                          )}
                        </select>
                      </label>
                    </>
                  ) : (
                    <>
                      {field(
                        "API 주소",
                        p.URL,
                        (x) => edit({ URL: x }),
                        "http://localhost:1234/v1",
                      )}
                      {field("API 키 환경 변수", p.KeyEnv, (x) =>
                        edit({ KeyEnv: x }),
                      )}
                    </>
                  )}
                  {field("모델 필터 정규식", p.Filter, (x) =>
                    edit({ Filter: x }),
                  )}
                  {toggle("사용", p.Enabled, (x) => edit({ Enabled: x }))}
                  <ModelContext
                    key={p.Original}
                    provider={p}
                    catalog={catalog}
                    change={(ContextLengths) => edit({ ContextLengths })}
                  />
                </>
              ),
            )}
          </>
        )}
        {tab === 2 && (
          <>
            <CatalogStatus catalog={catalog} />
            <h3>후보 평가</h3>
            <ModelPicker
              label="기본 Decisions 모델"
              choices={decisionChoices}
              value={d.default_model_id}
              loading={catalog.loading}
              change={(x) => decisions({ default_model_id: x })}
            />
            <h3>Decisions 공급자</h3>
            {collection(
              judges,
              (v) => decisions({ providers: v }),
              "공급자",
              { id: "", protocol: "jev", base_url: "" },
              (p) => (p.id ? p.id + " · " + p.protocol : ""),
              (p, edit) => (
                <>
                  {field("공급자 ID", p.id, (x) => edit({ id: x }))}
                  {select(
                    "프로토콜",
                    p.protocol,
                    ["jev", "openai", "gemini", "systemone"],
                    (x) => edit({ protocol: x }),
                  )}
                  {field("API 주소", p.base_url, (x) => edit({ base_url: x }))}
                  {field("API 키 환경 변수", p.api_key_env, (x) =>
                    edit({ api_key_env: x }),
                  )}
                  {field("모델 필터 정규식", p.model_filter_regex, (x) =>
                    edit({ model_filter_regex: x }),
                  )}
                  {number("제한 시간(ms)", p.timeout_ms, (x) =>
                    edit({ timeout_ms: x }),
                  )}
                </>
              ),
            )}
            <h3>모델 별칭</h3>
            {collection(
              aliases,
              (v) => decisions({ models: v }),
              "모델",
              { id: "", provider_id: "", model: "" },
              (p) => p.id,
              (m, edit) => (
                <>
                  {field("모델 ID", m.id, (x) => edit({ id: x }))}
                  {select(
                    "공급자",
                    m.provider_id,
                    judges.map((p) => p.id),
                    (x) => edit({ provider_id: x, model: "" }),
                    "공급자 선택",
                  )}
                  <ModelPicker
                    single
                    label="실제 모델명"
                    key={m.provider_id}
                    choices={upstream(
                      catalog.data?.Judges ?? [],
                      m.provider_id,
                    )}
                    value={m.model}
                    change={(x) => edit({ model: x })}
                    loading={catalog.loading}
                  />
                  {number("문맥 길이", m.context_window, (x) =>
                    edit({ context_window: x }),
                  )}
                </>
              ),
            )}
          </>
        )}
        {tab === 3 && (
          <>
            <h3>검색 서버</h3>
            {c.Overrides?.length ? (
              <p>실행 중에는 {c.Overrides.join(", ")} 값이 우선해요.</p>
            ) : null}
            <div className="form-grid">
              {select(
                "검색 방식",
                s.driver,
                ["qdrant", "opensearch"],
                (x) => search({ driver: x }),
                "사용 안 함",
              )}
              {field(
                "서버 주소",
                s.url,
                (x) => search({ url: x }),
                "http://127.0.0.1:17333",
              )}
              {field("색인 접두사", s.index, (x) => search({ index: x }), "q3")}
              {field("인증 토큰 환경 변수", s.token_env, (x) =>
                search({ token_env: x }),
              )}
            </div>
            {s.driver === "qdrant" &&
              field(
                "Garu 폴더",
                s.garu_dir,
                (x) => search({ garu_dir: x }),
                "Q3 데이터 폴더/garu/node_modules/garu-ko",
              )}
            <h3>임베딩</h3>
            {e.enabled && e.provider_id && <CatalogStatus catalog={catalog} />}
            {toggle("의미 검색과 BM25 함께 사용", e.enabled, (x) =>
              embed({ enabled: x }),
            )}
            {e.enabled && (
              <div className="form-grid">
                {select(
                  "임베딩 공급자",
                  e.provider_id,
                  c.Providers.filter(
                    (p) =>
                      p.Enabled &&
                      [
                        "openai-compatible",
                        "openrouter",
                        "grok",
                        "xai",
                      ].includes(p.Type),
                  ).map((p) => p.ID),
                  (x) =>
                    embed({
                      provider_id: x,
                      model: x === e.provider_id ? e.model : "",
                    }),
                  "주소 직접 입력",
                )}
                {e.provider_id ? (
                  <ModelPicker
                    single
                    key={e.provider_id}
                    label="임베딩 모델"
                    value={e.model}
                    change={(x) => embed({ model: x })}
                    choices={upstream(llms, e.provider_id)}
                    loading={catalog.loading}
                  />
                ) : (
                  <DirectPicker
                    key={JSON.stringify([
                      c.Revision,
                      e.base_url,
                      e.api_key_env,
                    ])}
                    endpoint={e.base_url}
                    keyEnv={e.api_key_env}
                    value={e.model}
                    change={(x) => embed({ model: x })}
                    saved={
                      !!e.base_url &&
                      !storedEmbedding?.provider_id &&
                      storedEmbedding?.base_url === e.base_url &&
                      storedEmbedding?.api_key_env === e.api_key_env
                    }
                  />
                )}
                {!e.provider_id && (
                  <>
                    {field("API 주소", e.base_url, (x) =>
                      embed({ base_url: x }),
                    )}
                    {field("API 키 환경 변수", e.api_key_env, (x) =>
                      embed({ api_key_env: x }),
                    )}
                  </>
                )}
                {number("차원", e.dimensions, (x) => embed({ dimensions: x }))}
                {number("제한 시간(ms)", e.timeout_ms, (x) =>
                  embed({ timeout_ms: x }),
                )}
                {field("질의 접두사", e.query_prefix, (x) =>
                  embed({ query_prefix: x }),
                )}
                {field("문서 접두사", e.document_prefix, (x) =>
                  embed({ document_prefix: x }),
                )}
                {field("모델 버전", e.revision, (x) => embed({ revision: x }))}
              </div>
            )}
            <p>
              연결 확인은 색인이 없으면 생성하고 예시 문장으로 검색해요.
              저장하면 원문과 임베딩을 설정한 서버에 보냅니다.
            </p>
            <button
              className="outline"
              disabled={!s.driver}
              onClick={() => void run("probe")}
            >
              검색 연결 확인
            </button>
          </>
        )}
        {tab === 4 && (
          <>
            <h3>LLM · Decisions 게이트웨이</h3>
            <p role="status" className={address ? "online" : ""}>
              {address ? "리스닝 중 · " + address : "중지됨"}
            </p>
            <div className="form-grid">
              {field("리스닝 IP", g.listen_ip, (x) =>
                gateway({ listen_ip: x }),
              )}
              {number("포트", g.port, (x) => gateway({ port: x }))}
              {toggle("게이트웨이 실행", g.enabled, (x) =>
                gateway({ enabled: x }),
              )}
              {toggle("인증 생략 · 로컬만", g.no_auth, (x) =>
                gateway({ no_auth: x }),
              )}
            </div>
            <p>
              같은 포트에서 /v1/chat/completions, /v1/responses, /v1/embeddings,
              /v1/decisions를 제공해요. 외부 IP에서는 API 키가 필요해요.
            </p>
            <h3>접근 키</h3>
            {c.Keys.map((id) => (
              <div className="key-row" key={id}>
                <code>{id}…</code>
                <button
                  className="link"
                  onClick={() =>
                    patch({
                      Remove: removed.includes(id)
                        ? removed.filter((y) => y !== id)
                        : [...removed, id],
                    })
                  }
                >
                  {removed.includes(id) ? "폐기 취소" : "저장 시 폐기"}
                </button>
              </div>
            ))}
            {toggle("저장할 때 새 API 키 발급", c.Generate, (x) =>
              patch({ Generate: x }),
            )}
            <p>
              클라이언트는 Bearer 인증을 사용해요. 발급한 키는 한 번만
              표시됩니다.
            </p>
          </>
        )}
        {tab === 5 && (
          <ToolSettings
            key={c.Revision}
            config={c}
            patch={patch}
            locked={busy || locked || dirty}
          />
        )}
      </fieldset>
      {key && (
        <div className="new-key">
          <code>{key}</code>
          <button
            className="outline"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(key);
                notify("키를 복사했어요");
              } catch {
                fail("키를 직접 복사해 주세요");
              }
            }}
          >
            <Copy />
            복사
          </button>
        </div>
      )}
      <footer>
        <div role="status" className={errorText ? "error" : ""}>
          {errorText ||
            (busy
              ? "확인 중…"
              : message ||
                (locked
                  ? "작업이 끝나면 저장할 수 있어요"
                  : dirty
                    ? "저장하지 않은 변경 사항"
                    : ""))}
        </div>
        <button
          className="icon"
          title="저장된 설정 다시 불러오기"
          aria-label="다시 불러오기"
          disabled={busy}
          onClick={() => void run("settings")}
        >
          <RotateCw />
        </button>
        <button
          className="primary"
          disabled={busy || locked || invalidContext}
          onClick={() => void run("configure")}
        >
          <Check />
          저장 및 적용
        </button>
      </footer>
    </div>
  );
}

const connectionStates: Record<string, string> = {
  connected: "연결됨",
  disabled: "사용 안 함",
  connecting: "연결 중",
  authorizing: "인증 중",
  auth_required: "인증 필요",
  insufficient_scope: "권한 부족",
  missing_secret: "인증 정보 없음",
  error: "연결 실패",
};
function ToolSettings({
  config: c,
  patch,
  locked,
}: {
  config: Config;
  patch: (v: Partial<Config>) => void;
  locked: boolean;
}) {
  const mode = c.Search.tool_approval || "request";
  const gc = c.LoomGC;
  const editGC = (values: Partial<LoomGC>) =>
    patch({ LoomGC: { ...gc, ...values } });
  const [status, setStatus] = useState<MCPStatus>();
  const [error, fail] = useState("");
  const [pending, wait] = useState(false);
  const [version, bump] = useState(0);
  useEffect(() => {
    let live = true,
      timer: number;
    async function update() {
      try {
        const result = await api<MCPStatus>("mcpStatus");
        if (!live) return;
        setStatus(result);
        if (
          result.Busy ||
          result.Servers?.some(
            (s) => s.state === "authorizing" || s.state === "connecting",
          )
        )
          timer = window.setTimeout(update, 750);
      } catch (e) {
        if (live) fail(errorMessage(e));
      }
    }
    void update();
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [version]);
  async function action(id: string, kind: string) {
    wait(true);
    fail("");
    try {
      await api("mcpAction", { ID: id, Kind: kind, Revision: c.Revision });
      setStatus({ Busy: true });
      bump((x) => x + 1);
    } catch (e) {
      fail(errorMessage(e));
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <h3 id="approval-title">도구 호출 승인</h3>
      <div
        className="theme-options approval-options"
        role="group"
        aria-labelledby="approval-title"
      >
        {(
          [
            ["request", "매번 확인"],
            ["auto", "Auto Guard"],
            ["always", "항상 승인"],
          ] as const
        ).map(([value, label]) => (
          <button
            key={value}
            type="button"
            aria-pressed={mode === value}
            onClick={() =>
              patch({ Search: { ...c.Search, tool_approval: value } })
            }
          >
            {label}
          </button>
        ))}
      </div>
      <p aria-live="polite" className={mode === "always" ? "error" : ""}>
        {mode === "always"
          ? "모든 에이전트가 파일 삭제, 명령 실행, 브라우저와 MCP 호출도 확인 없이 수행해요. 신뢰하는 환경에서만 사용하세요."
          : mode === "auto"
            ? "사용자 요청과 도구 인자를 에이전트의 Decisions 모델에 보내요. 안전하다고 판단한 호출만 자동 승인하고 판단이 불확실하거나 모델을 사용할 수 없으면 직접 확인해요."
            : "셸 명령, 브라우저, MCP 등 승인 대상 도구를 실행할 때마다 물어봐요."}
      </p>
      <small>
        모든 에이전트에 적용돼요. 작업 시작·종료와 사용자 질문은 제외돼요.
      </small>
      <h3>MCP 서버</h3>
      <p>
        사용을 켜고 저장하면 서버에 연결해요. 표준 입출력 서버는 이 컴퓨터에서
        실행돼요.
      </p>
      {status?.Busy && <p role="status">서버에 연결하고 있어요…</p>}
      {(error || status?.Error) && (
        <p role="alert" className="error">
          {error || status?.Error}
        </p>
      )}
      {collection(
        c.MCP ?? [],
        (MCP) => patch({ MCP }),
        "서버",
        { id: "", transport: "http", enabled: false },
        (m) => {
          const row = status?.Servers?.find((x) => x.id === m.id);
          return (
            m.id &&
            m.id +
              " · " +
              (locked
                ? "저장 후 확인"
                : row
                  ? (connectionStates[row.state] ?? row.state) +
                    (row.state === "connected"
                      ? " · 도구 " + row.tools + "개"
                      : "")
                  : m.transport)
          );
        },
        (m, edit) => {
          const auth = m.auth;
          const row = status?.Servers?.find((x) => x.id === m.id);
          const authType =
            auth?.source === "keyring" ? "keyring" : (auth?.type ?? "none");
          const controls = (kind: string, label: string) => (
            <button
              className="link"
              disabled={locked || pending || status?.Busy}
              onClick={() => void action(m.id, kind)}
            >
              {label}
            </button>
          );
          return (
            <>
              {field("서버 ID", m.id, (id) => edit({ id }), "docs")}
              {select(
                "연결 방식",
                m.transport,
                ["http", "stdio"],
                (transport) =>
                  edit({
                    transport,
                    url: undefined,
                    command: undefined,
                    args: undefined,
                    env: undefined,
                    auth: undefined,
                  }),
              )}
              {m.transport === "stdio" ? (
                <>
                  {field(
                    "실행 파일",
                    m.command,
                    (command) => edit({ command }),
                    "실행 파일 이름 또는 경로",
                  )}
                  <label>
                    인자 · 한 줄에 하나
                    <textarea
                      rows={3}
                      value={m.args?.join("\n") ?? ""}
                      onChange={(e) =>
                        edit({
                          args: e.target.value
                            ? e.target.value.split("\n")
                            : [],
                        })
                      }
                    />
                  </label>
                  {m.env && (
                    <small>
                      설정 파일의 환경 변수 {Object.keys(m.env).join(", ")}
                    </small>
                  )}
                </>
              ) : (
                <>
                  {field(
                    "서버 URL",
                    m.url,
                    (url) => edit({ url }),
                    "https://example.com/mcp",
                  )}
                  {select(
                    "인증 방식",
                    authType,
                    ["none", "bearer", "basic", "oauth"],
                    (type) =>
                      edit({ auth: type === "none" ? undefined : { type } }),
                  )}
                  {authType === "bearer" &&
                    field(
                      "토큰 환경 변수",
                      auth?.token_env,
                      (token_env) =>
                        edit({
                          auth: { type: "bearer", source: "env", token_env },
                        }),
                      "MCP_TOKEN",
                    )}
                  {authType === "basic" && (
                    <>
                      {field(
                        "사용자명 환경 변수",
                        auth?.username_env,
                        (username_env) =>
                          edit({
                            auth: {
                              ...auth,
                              type: "basic",
                              source: "env",
                              username_env,
                            },
                          }),
                      )}
                      {field(
                        "비밀번호 환경 변수",
                        auth?.password_env,
                        (password_env) =>
                          edit({
                            auth: {
                              ...auth,
                              type: "basic",
                              source: "env",
                              password_env,
                            },
                          }),
                      )}
                    </>
                  )}
                  {authType === "oauth" && (
                    <>
                      {field("발급자 URL (선택)", auth?.issuer, (issuer) =>
                        edit({ auth: { ...auth, type: "oauth", issuer } }),
                      )}
                      {field(
                        "클라이언트 ID (선택)",
                        auth?.client_id,
                        (client_id) =>
                          edit({ auth: { ...auth, type: "oauth", client_id } }),
                      )}
                    </>
                  )}
                </>
              )}
              {toggle("사용", m.enabled, (enabled) => edit({ enabled }))}
              {m.enabled && row && (
                <div className="mcp-actions">
                  {row.error && <small>{row.error}</small>}
                  {row.state === "authorizing" ? (
                    controls("cancel", "로그인 취소")
                  ) : (
                    <>
                      {controls("reconnect", "다시 연결")}
                      {authType === "oauth" &&
                        (row.state === "connected"
                          ? controls("logout", "로그아웃")
                          : controls("login", "로그인"))}
                    </>
                  )}
                </div>
              )}
            </>
          );
        },
      )}
      <h3>Loom 저장소</h3>
      <p>16 KiB를 넘는 도구 결과는 에이전트와 프로젝트별로 보관해요.</p>
      <div className="form-grid">
        {number(
          "결과 하나의 한도 (MiB)",
          c.LoomMaxArtifactBytes / 1048576,
          (x) => patch({ LoomMaxArtifactBytes: Math.round(x * 1048576) }),
        )}
        {number("저장소 한도 (MiB)", c.LoomMaxStoreBytes / 1048576, (x) =>
          patch({ LoomMaxStoreBytes: Math.round(x * 1048576) }),
        )}
      </div>
      {toggle("Loom 자동 GC", !gc.disabled, (enabled) =>
        editGC({ disabled: !enabled }),
      )}
      <p>
        시작 사용률을 넘으면 목표 사용률까지 오래된 미참조 자료부터 정리해요.
        대화에서 참조하는 자료와 보호 시간 안에 생성한 자료는 수동 정리에서도
        유지해요.
      </p>
      <div className="form-grid">
        {number(
          "시작 사용률 (%)",
          Number((gc.trigger_ratio * 100).toFixed(4)),
          (x) => editGC({ trigger_ratio: x / 100 }),
        )}
        {number(
          "목표 사용률 (%)",
          Number((gc.target_ratio * 100).toFixed(4)),
          (x) => editGC({ target_ratio: x / 100 }),
        )}
        {number("보호 시간 (시간)", gc.grace_hours, (grace_hours) =>
          editGC({ grace_hours }),
        )}
      </div>
      <p>
        예상 회수량 조회와 수동 정리는 사용량과 저장소 → Loom에서 할 수 있어요.
      </p>
    </>
  );
}
