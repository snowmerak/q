import type { Root } from "mdast";
import Markdown, { type Components } from "react-markdown";
import katex from "rehype-katex";
import breaks from "remark-breaks";
import gfm from "remark-gfm";
import math from "remark-math";
import { visit } from "unist-util-visit";
import "katex/dist/katex.min.css";

// Two prices such as "$5 to $10" can look like a single inline formula.
// Inspect only parsed math nodes, leaving code and escaped dollars alone.
function preservePrices(source: string) {
  return (tree: Root) => {
    visit(tree, "inlineMath", (node, index, parent) => {
      const start = node.position?.start.offset;
      const end = node.position?.end.offset;
      if (!parent || index == null || start == null || end == null) return;
      if (/\d/.test(source[start + 1]) && /\d/.test(source.charAt(end))) {
        parent.children[index] = {
          type: "text",
          value: source.slice(start, end),
        };
      }
    });
  };
}

export default function MathMarkdown({
  text,
  components,
}: {
  text: string;
  components: Components;
}) {
  return (
    <Markdown
      remarkPlugins={[gfm, math, [preservePrices, text], breaks]}
      rehypePlugins={[[katex, { trust: false, maxSize: 20 }]]}
      components={components}
    >
      {text}
    </Markdown>
  );
}
