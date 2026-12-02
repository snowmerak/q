import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { MarkdownContent } from "./markdown-content";

describe("MarkdownContent", () => {
  it("renders emphasis and single line breaks", () => {
    const html = renderToStaticMarkup(<MarkdownContent content={"**bold** and *italic*\nnext"} />);
    expect(html).toContain("<strong>bold</strong> and <em>italic</em><br/>");
    expect(html).toContain("next</p>");
  });

  it("renders GFM strikethrough and scrollable tables", () => {
    const html = renderToStaticMarkup(
      <MarkdownContent content={"~~old~~\n\n| Key | Value |\n| --- | --- |\n| a | b |"} />,
    );
    expect(html).toContain("<del>old</del>");
    expect(html).toContain('<div class="my-1.5 max-w-full overflow-x-auto"><table>');
    expect(html).toContain("<th>Key</th>");
    expect(html).toContain("<td>b</td>");
  });

  it("highlights fenced code in a horizontally scrollable block", () => {
    const html = renderToStaticMarkup(
      <MarkdownContent content={'```js\nconsole.log("hi");\n```'} />,
    );
    expect(html).toMatch(/<pre class="[^"]*overflow-x-auto/);
    expect(html).toMatch(/<code class="[^"]*hljs[^"]*language-js/);
    expect(html).toContain('<span class="hljs-string">&quot;hi&quot;</span>');
  });

  it("opens links in a new tab with safe attributes", () => {
    const html = renderToStaticMarkup(<MarkdownContent content="[Example](https://example.com)" />);
    expect(html).toContain(
      '<a href="https://example.com" target="_blank" rel="noopener noreferrer">Example</a>',
    );
  });

  it("uses foreground colors for the surrounding bubble tone", () => {
    expect(renderToStaticMarkup(<MarkdownContent content="Hi" />)).toContain("text-card-foreground");
    expect(renderToStaticMarkup(<MarkdownContent content="Hi" tone="inverted" />)).toContain(
      "text-primary-foreground",
    );
  });

  it("does not render raw script tags", () => {
    const html = renderToStaticMarkup(
      <MarkdownContent content={"<script>alert(1)</script>\n\n**Safe**"} />,
    );
    expect(html).not.toContain("<script");
    expect(html).toContain("<strong>Safe</strong>");
  });
});
