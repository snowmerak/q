import { useEffect, useState } from "react";
import { api, errorMessage, type Selection } from "./api";

type Page = { Preview: string; More: boolean; Next: number; Size: number };

export function LoomPreview({ id, scope }: { id: string; scope: Selection }) {
  const { Agent, Session, Project } = scope;
  const [offsets, setOffsets] = useState([0]);
  const [page, setPage] = useState<Page>();
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const offset = offsets[offsets.length - 1];
  const ref = "loom://" + id;
  useEffect(() => {
    let live = true;
    void api<Page>("loom", { Agent, Session, Project, ID: id, Offset: offset })
      .then((result) => {
        if (!live) return;
        if (result.Preview == null) {
          setError("이 저장소에서 Loom 자료를 찾지 못했어요.");
          return;
        }
        setPage(result);
      })
      .catch((e) => {
        if (live) setError(errorMessage(e));
      });
    return () => {
      live = false;
    };
  }, [Agent, Session, Project, id, offset, offsets]);

  function navigate(next: number[]) {
    setError("");
    setPage(undefined);
    setOffsets(next);
  }
  return (
    <section className="loom-preview" aria-label="Loom 원문">
      <div className="loom-toolbar">
        <strong>Loom 원문</strong>
        {page && <span>{page.Size.toLocaleString("ko-KR")}바이트</span>}
        <button
          title={ref}
          onClick={() =>
            void navigator.clipboard
              .writeText(ref)
              .then(() => setCopied(true))
              .catch(() => setCopied(false))
          }
        >
          {copied ? "복사했어요" : "참조 복사"}
        </button>
      </div>
      {error ? (
        <p role="alert">
          {error}{" "}
          <button onClick={() => navigate([...offsets])}>다시 시도</button>
        </p>
      ) : page ? (
        <pre key={offset} tabIndex={0}>
          {page.Preview || "빈 결과"}
        </pre>
      ) : (
        <p role="status">읽는 중…</p>
      )}
      {(offset > 0 || page?.More) && (
        <div className="loom-paging">
          <button
            disabled={!offset}
            onClick={() => navigate(offsets.slice(0, -1))}
          >
            이전
          </button>
          <span>{offsets.length}쪽</span>
          <button
            disabled={!page?.More}
            onClick={() => page && navigate([...offsets, page.Next])}
          >
            다음
          </button>
        </div>
      )}
    </section>
  );
}
