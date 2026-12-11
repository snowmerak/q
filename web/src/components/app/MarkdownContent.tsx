import Markdown, { type Components } from "react-markdown";
import rehypeHighlight from "rehype-highlight";
import remarkBreaks from "remark-breaks";
import remarkGfm from "remark-gfm";
import { cn } from "@/lib/utils";

const markdownComponents: Components = {
  a: ({ node: _node, ...props }) => (
    <a {...props} target="_blank" rel="noopener noreferrer" />
  ),
  code: ({ node: _node, className, ...props }) => (
    <code {...props} className={cn("rounded px-1 py-0.5 font-mono text-xs", className)} />
  ),
  pre: ({ node: _node, ...props }) => (
    <pre
      {...props}
      className="max-w-full overflow-x-auto whitespace-pre rounded-lg border border-border/60 bg-muted p-2.5 font-mono text-xs text-foreground [overflow-wrap:normal] [&_code]:rounded-none [&_code]:bg-transparent [&_code]:p-0"
    />
  ),
  table: ({ node: _node, ...props }) => (
    <div className="my-1.5 max-w-full overflow-x-auto">
      <table {...props} />
    </div>
  ),
};

export function MarkdownContent({
  content,
  tone = "default",
  className,
}: {
  content: string;
  tone?: "default" | "inverted";
  className?: string;
}) {
  return (
    <div
      className={cn(
        "min-w-0 max-w-full space-y-1.5 break-words leading-relaxed [overflow-wrap:anywhere]",
        "[&_p+p]:mt-1.5 [&_ul]:list-disc [&_ol]:list-decimal [&_:is(ul,ol)]:pl-5 [&_li+li]:mt-0.5",
        "[&_blockquote]:border-l-2 [&_blockquote]:pl-2.5 [&_hr]:border-t",
        "[&_:is(h1,h2,h3,h4)]:font-semibold [&_h1]:text-lg [&_h2]:text-base",
        "[&_a]:underline [&_a]:underline-offset-2 [&_a:hover]:decoration-2",
        "[&_table]:w-max [&_table]:min-w-full [&_table]:border-collapse",
        "[&_:is(th,td)]:max-w-[20rem] [&_:is(th,td)]:border [&_:is(th,td)]:px-2 [&_:is(th,td)]:py-1 [&_th]:font-semibold",
        tone === "inverted"
          ? "text-primary-foreground [&_:is(th,code:not(pre_*))]:bg-primary-foreground/12 [&_:is(blockquote,hr,th,td)]:border-primary-foreground/35"
          : "text-card-foreground [&_:is(th,code:not(pre_*))]:bg-muted [&_:is(blockquote,hr,th,td)]:border-border",
        className,
      )}
    >
      <Markdown
        components={markdownComponents}
        rehypePlugins={[rehypeHighlight]}
        remarkPlugins={[remarkGfm, remarkBreaks]}
        skipHtml
      >
        {content}
      </Markdown>
    </div>
  );
}
