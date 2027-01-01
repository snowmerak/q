import { useEffect, useState } from "react";
import { List, RefreshCw, Search, X } from "lucide-react";
import {
  api,
  errorMessage,
  type AgentLabel,
  type AgentModels,
  type View,
} from "./api";

export type Choice = { ID: string; Provider: string; Model: string };
type Catalog = {
  Models: Choice[];
  Judges: Choice[];
  ContextLengths: Record<string, number>;
  Partial: boolean;
};

export function useCatalog(revision?: number) {
  const [result, setResult] = useState<{ revision: number; data: Catalog }>();
  const [error, report] = useState("");
  const [loading, setLoading] = useState(false);
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    if (revision === undefined) return;
    let live = true;
    async function load() {
      setLoading(true);
      report("");
      try {
        const data = await api<Catalog>("catalog", { Refresh: refresh > 0 });
        if (live) setResult({ revision: revision!, data });
      } catch (e) {
        if (live) report(errorMessage(e));
      } finally {
        if (live) {
          setLoading(false);
        }
      }
    }
    const id = window.setTimeout(() => void load(), 0);
    return () => {
      live = false;
      window.clearTimeout(id);
    };
  }, [revision, refresh]);
  const data = result?.revision === revision ? result?.data : undefined;
  return { data, loading, error, refresh: () => setRefresh((x) => x + 1) };
}

export function CatalogStatus({
  catalog,
}: {
  catalog: ReturnType<typeof useCatalog>;
}) {
  const { loading, error, data, refresh } = catalog;
  return (
    <div className="catalog-status">
      <small role="status" className={error ? "error" : ""}>
        {loading
          ? "공급자별 모델을 불러오는 중…"
          : error ||
            (data
              ? "LLM " +
                data.Models.length +
                "개 · Decisions " +
                data.Judges.length +
                "개" +
                (data.Partial ? " · 일부 공급자 미연결" : "")
              : "")}
      </small>
      <button
        type="button"
        className="link"
        disabled={loading}
        onClick={refresh}
      >
        <RefreshCw />
        목록 새로고침
      </button>
    </div>
  );
}

export function fallbackModels(ids: string[]): Choice[] {
  return ids.map((ID) => {
    const i = ID.indexOf("/");
    return {
      ID,
      Provider: i > 0 && !ID.startsWith("group:") ? ID.slice(0, i) : "",
      Model: i > 0 ? ID.slice(i + 1) : ID,
    };
  });
}
export function upstream(choices: Choice[], provider: string) {
  return choices
    .filter((x) => provider && x.Provider === provider)
    .map((x) => ({ ...x, ID: x.Model }));
}

type Props = {
  label: string;
  value?: string;
  choices: Choice[];
  change: (x: string) => void;
  empty?: string;
  single?: boolean;
  loading?: boolean;
};

export function ModelPicker({
  label,
  value = "",
  choices,
  change,
  empty = "선택 안 함",
  single,
  loading,
}: Props) {
  const [custom, setCustom] = useState(false);
  const [provider, setProvider] = useState("");
  const [query, filter] = useState<string>();
  const unique = new Map(choices.filter((x) => x.ID).map((x) => [x.ID, x]));
  const groups = new Map<string, Choice[]>();
  for (const x of unique.values()) {
    const group = x.Provider || "모델 그룹";
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group)!.push(x);
  }
  const selected = groups.has(provider) ? provider : "";
  const providers = [...groups.keys()].sort();
  const term = query?.trim().toLowerCase();
  const matches = providers
    .filter((p) => !selected || selected === p)
    .map((p) => ({
      p,
      list: groups
        .get(p)!
        .filter(
          (x) =>
            !term ||
            [p, x.ID, x.Model].some((v) => v.toLowerCase().includes(term)),
        )
        .sort((a, b) => a.ID.localeCompare(b.ID)),
    }))
    .filter((g) => g.list.length);
  const present = matches.some((g) => g.list.some((x) => x.ID === value));
  const options = (list: Choice[]) =>
    list.map((x) => (
      <option key={x.ID} value={x.ID}>
        {x.ID}
      </option>
    ));
  return (
    <div className="model-picker">
      <div className="model-title">
        <span>{label}</span>
        {!custom && (unique.size > 7 || query !== undefined) && (
          <button
            className="icon"
            type="button"
            aria-label={label + " 검색"}
            aria-pressed={query !== undefined}
            onClick={() => filter(query === undefined ? "" : undefined)}
          >
            {query === undefined ? <Search /> : <X />}
          </button>
        )}
      </div>
      {custom ? (
        <div className="row">
          <input
            aria-label={label + " 직접 입력"}
            autoFocus
            value={value}
            placeholder={single ? "모델 ID" : "공급자/모델 ID"}
            onChange={(e) => change(e.target.value)}
          />
          <button
            className="icon"
            aria-label={label + " 목록으로"}
            type="button"
            onClick={() => setCustom(false)}
          >
            <List />
          </button>
        </div>
      ) : (
        <>
          {query !== undefined && (
            <input
              autoFocus
              placeholder="공급자 또는 모델 검색"
              aria-label={label + " 검색어"}
              value={query}
              onChange={(e) => filter(e.target.value)}
            />
          )}
          <div className={single ? "" : "model-pair"}>
            {!single && (
              <select
                aria-label={label + " 공급자"}
                value={selected}
                onChange={(e) => {
                  setProvider(e.target.value);
                  filter(undefined);
                }}
              >
                <option value="">전체 공급자</option>
                {providers.map((p) => (
                  <option key={p} value={p}>
                    {p} ({groups.get(p)!.length})
                  </option>
                ))}
              </select>
            )}
            <select
              aria-label={label}
              title={value}
              value={value}
              onChange={(e) => {
                if (e.target.value === "__q3_custom__") {
                  setCustom(true);
                  return;
                }
                change(e.target.value);
                filter(undefined);
              }}
            >
              <option value="">{empty}</option>
              {value && !present && (
                <option value={value}>{value} (현재 선택)</option>
              )}
              {matches.length === 0 && (
                <option disabled>
                  {loading
                    ? "조회 중…"
                    : term
                      ? "검색 결과 없음"
                      : "조회된 모델 없음"}
                </option>
              )}
              {matches.map(({ p, list }) =>
                single ? (
                  options(list)
                ) : (
                  <optgroup key={p} label={p}>
                    {options(list)}
                  </optgroup>
                ),
              )}
              <option value="__q3_custom__">직접 입력…</option>
            </select>
          </div>
        </>
      )}
    </div>
  );
}

export function AgentModelPanel({
  view,
  agent,
  locked,
  back,
  save,
}: {
  view: View;
  agent: AgentLabel;
  locked: boolean;
  back: () => void;
  save: (models: AgentModels) => Promise<void>;
}) {
  const catalog = useCatalog(view.Revision);
  const llms = catalog.data?.Models ?? fallbackModels(view.Models);
  const [draft, setDraft] = useState(agent.Models);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  async function submit() {
    setSaving(true);
    try {
      await save(draft);
      back();
    } catch (e) {
      setError(errorMessage(e));
      setSaving(false);
    }
  }
  const picker = (
    role: keyof AgentModels,
    label: string,
    inherited: string,
  ) => (
    <ModelPicker
      label={label}
      value={draft[role]}
      choices={role === "Decisions" ? (catalog.data?.Judges ?? []) : llms}
      empty={"전역 설정 · " + inherited}
      loading={catalog.loading}
      change={(id) => setDraft((prev) => ({ ...prev, [role]: id }))}
    />
  );
  return (
    <div className="agent-models">
      <h2>{agent.Alias} · 기본 모델</h2>
      <p>이 에이전트의 모든 대화와 프로젝트에 적용해요.</p>
      <CatalogStatus catalog={catalog} />
      <fieldset disabled={saving || locked}>
        {picker("Chat", "대화 모델", view.Model || "미지정")}
        {picker("Review", "회고 모델", view.MemoryModel || "대화 모델 사용")}
        {picker("Decisions", "디시즌 모델", view.Decisions || "미지정")}
      </fieldset>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div className="row">
        <button className="outline" disabled={saving} onClick={back}>
          취소
        </button>
        <button
          className="primary"
          disabled={saving || locked}
          onClick={() => void submit()}
        >
          {saving ? "저장 중…" : "저장"}
        </button>
      </div>
    </div>
  );
}

export function ChatModelPanel({
  revision,
  models,
  model,
  defaultModel,
  apply,
}: {
  revision: number;
  models: string[];
  model: string;
  defaultModel: string;
  apply: (v: string) => void;
}) {
  const catalog = useCatalog(revision);
  const [value, set] = useState(model);
  return (
    <>
      <h2>대화 모델</h2>
      <p>
        이 창에서 임시로 사용할 모델을 고르세요. 에이전트를 바꾸면 기본 모델로
        돌아가요.
      </p>
      <CatalogStatus catalog={catalog} />
      <ModelPicker
        label="대화 모델"
        value={value}
        empty={"기본 모델 · " + (defaultModel || "미지정")}
        choices={catalog.data?.Models ?? fallbackModels(models)}
        loading={catalog.loading}
        change={set}
      />
      <button className="primary full" onClick={() => apply(value.trim())}>
        적용하기
      </button>
    </>
  );
}

export function DirectPicker({
  value,
  change,
  saved,
  endpoint,
  keyEnv,
}: {
  endpoint?: string;
  keyEnv?: string;
  value?: string;
  change: (v: string) => void;
  saved: boolean;
}) {
  const [models, set] = useState<Choice[]>([]);
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const [count, retry] = useState(0);
  useEffect(() => {
    if (!saved && !count) return;
    let live = true;
    const timer = window.setTimeout(() => {
      wait(true);
      fail("");
      api<string[]>(
        "embeddingModels",
        saved
          ? {}
          : {
              Settings: {
                Embedding: { base_url: endpoint, api_key_env: keyEnv },
              },
            },
      )
        .then((list) => {
          if (live)
            set(
              list.map((id) => ({ ID: id, Provider: "직접 연결", Model: id })),
            );
        })
        .catch((e) => {
          if (live) fail(errorMessage(e));
        })
        .finally(() => {
          if (live) wait(false);
        });
    }, 0);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [saved, count, endpoint, keyEnv]);
  return (
    <div>
      <ModelPicker
        label="임베딩 모델"
        single
        value={value}
        change={change}
        choices={models}
        loading={busy}
      />
      <div className="catalog-status">
        <small>
          {error ||
            (busy
              ? "조회 중…"
              : !saved && !count
                ? "주소 입력 후 조회"
                : models.length + "개")}
        </small>
        <button
          type="button"
          className="link"
          disabled={busy || !endpoint}
          onClick={() => retry((n) => n + 1)}
        >
          모델 조회
        </button>
      </div>
    </div>
  );
}
