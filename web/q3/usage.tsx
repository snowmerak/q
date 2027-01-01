import { useEffect, useState } from "react";
import { api, errorMessage, type Selection, type View } from "./api";
import "./usage.css";

type Item = { ID: string; Tool: string; Time: number; Size: number };
type Store = { Limit: number; Bytes: number; More: boolean; Entries?: Item[] };
const n = (x: number) => x.toLocaleString("ko-KR");
const size = (x: number) =>
  x >= 1048576
    ? (x / 1048576).toFixed(1) + " MiB"
    : n(Math.ceil(x / 1024)) + " KiB";
export const labels: Record<string, string> = {
  chat: "대화",
  review: "회고",
  compact: "압축",
  embed: "임베딩",
  decisions: "Decisions",
};

function Artifact({ item, scope }: { item: Item; scope: Selection }) {
  const [text, setText] = useState("");
  const [copied, setCopied] = useState(false);
  const ref = "loom://" + item.ID;
  return (
    <details
      onToggle={(e) => {
        if (e.currentTarget.open && !text)
          void api<{ Preview: string; More: boolean }>("loom", {
            ...scope,
            ID: item.ID,
          })
            .then((r) =>
              setText(
                (r.Preview ?? "") + (r.More ? "\n… 앞 32 KiB만 표시" : ""),
              ),
            )
            .catch((e) => setText(errorMessage(e)));
      }}
    >
      <summary>
        {item.Tool || "도구 결과"} · {size(item.Size)} ·{" "}
        {new Date(item.Time).toLocaleString("ko-KR")}
      </summary>
      <button
        className="outline"
        onClick={() =>
          void navigator.clipboard
            .writeText(ref)
            .then(() => setCopied(true))
            .catch(() => setCopied(false))
        }
      >
        {copied ? "복사했어요" : "참조 복사"}
      </button>
      <code>{ref}</code>
      <pre>{text || "읽는 중…"}</pre>
    </details>
  );
}
function Loom({ scope }: { scope: Selection }) {
  const [page, setPage] = useState(0);
  const [store, setStore] = useState<Store>();
  const [err, setError] = useState("");
  useEffect(() => {
    let live = true;
    void api<Store>("loom", { ...scope, Offset: page * 50 })
      .then((x) => {
        if (live) setStore(x);
      })
      .catch((e) => {
        if (live) setError(errorMessage(e));
      });
    return () => {
      live = false;
    };
  }, [scope, page]);
  if (err) return <p role="alert">{err}</p>;
  if (!store) return <p>저장소 확인 중…</p>;
  const left = Math.max(0, store.Limit - store.Bytes);
  return (
    <>
      <h3>
        {scope.Project ? "이 프로젝트" : "일반 대화"} · {size(left)} 남음
      </h3>
      <progress value={store.Bytes} max={store.Limit} />
      <p>
        {size(store.Bytes)} / {size(store.Limit)} · 기존 자료는 자동 삭제되지
        않아요.
      </p>
      {left < store.Limit * 0.1 && (
        <p role="alert">
          저장소가 거의 찼어요. 환경 설정 → 도구에서 한도를 늘릴 수 있어요.
        </p>
      )}
      {store.Entries?.map((item) => (
        <Artifact key={item.ID} item={item} scope={scope} />
      ))}
      {!store.Entries?.length && <p>저장된 도구 결과가 없어요.</p>}
      {(page > 0 || store.More) && (
        <div className="row">
          {[-1, 1].map((d) => (
            <button
              key={d}
              disabled={d < 0 ? !page : !store.More}
              onClick={() => {
                setStore(undefined);
                setPage(page + d);
              }}
            >
              {d < 0 ? "이전" : "다음"}
            </button>
          ))}
        </div>
      )}
    </>
  );
}
export function Usage({
  view,
  scope,
  compact,
  locked,
  showStatistics,
}: {
  view: View;
  scope: Selection;
  compact: () => void;
  locked: boolean;
  showStatistics: () => void;
}) {
  const [tab, setTab] = useState(scope.Session ? 0 : 1);
  const w = view.Window;
  const rows = (tab === 0 ? view.SessionUsage : view.Usage) ?? [];
  const total = rows.reduce((x, r) => x + r.Total, 0);
  const missing = rows.reduce((x, r) => x + r.Calls - r.Reported, 0);
  const cacheInput = rows.reduce((sum, r) => sum + r.CacheInputTokens, 0);
  const cacheHits = rows.reduce((sum, r) => sum + r.CacheHitTokens, 0);
  return (
    <div className="usage">
      <h2>사용량과 저장소</h2>
      <nav>
        {["현재 대화", "에이전트 전체", "Loom"].map((label, i) => (
          <button
            key={label}
            aria-pressed={tab === i}
            disabled={!scope.Session && i === 0}
            onClick={() => setTab(i)}
          >
            {label}
          </button>
        ))}
      </nav>
      {tab === 2 ? (
        <Loom scope={scope} />
      ) : (
        <>
          {tab === 0 && (
            <>
              <div className="row">
                <h3>문맥</h3>
                <button
                  className="outline"
                  disabled={locked || !!view.Executing}
                  onClick={compact}
                >
                  지금 압축
                </button>
              </div>
              {w.Limit > 0 ? (
                <>
                  <progress max={w.Limit} value={w.Used} />
                  <p>
                    {w.Model} · 최근 입력 추정 {n(w.Used)} / {n(w.Limit)} 토큰 ·
                    85%에서 자동 압축
                  </p>
                </>
              ) : (
                <p>첫 대화 요청 후 문맥 사용량을 확인할 수 있어요.</p>
              )}
            </>
          )}
          <div className="row">
            <h3>보고된 토큰 {n(total)}</h3>
            <button className="outline" onClick={showStatistics}>
              사용 통계 열기
            </button>
          </div>
          {cacheInput > 0 && (
            <p>
              캐시 적중률 {((100 * cacheHits) / cacheInput).toFixed(1)}% ·
              입력과 캐시 읽기를 함께 보고한 {n(cacheInput)}토큰 중{" "}
              {n(cacheHits)}토큰 재사용
            </p>
          )}
          <p>
            토큰 수 미제공 {n(missing)}회 · 취소와 실패를 포함한 누적
            호출입니다.
          </p>
          {rows.map((r) => (
            <article key={JSON.stringify([r.Kind, r.Model])}>
              <strong>
                {labels[r.Kind] || r.Kind} · {r.Model}
              </strong>
              <p>
                {n(r.Calls)}회 · {(r.Millis / 1000).toFixed(1)}초 · 실패{" "}
                {r.Failed} · 취소 {r.Cancelled}
              </p>
              {r.Reported > 0 && (
                <small>
                  입력 {n(r.Input)} · 출력 {n(r.Output)} · 합계 {n(r.Total)}
                </small>
              )}
              {r.CacheReadsReported > 0 || r.CacheWritesReported > 0 ? (
                <p>
                  캐시 읽기 {r.CacheReadsReported ? n(r.CacheRead) : "미제공"} ·
                  쓰기 {r.CacheWritesReported ? n(r.CacheWrite) : "미제공"}
                  {r.CacheInputTokens > 0 &&
                    ` · 적중률 ${((100 * r.CacheHitTokens) / r.CacheInputTokens).toFixed(1)}%`}
                </p>
              ) : (
                r.Kind !== "embed" && <p>캐시 통계 미제공</p>
              )}
            </article>
          ))}
        </>
      )}
    </div>
  );
}
