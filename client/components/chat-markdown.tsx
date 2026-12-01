import Markdown, { type Components } from "react-markdown";
import remarkBreaks from "remark-breaks";
import remarkGfm from "remark-gfm";

const components: Components = {
  a({ href, children }) {
    return href && /^https:\/\//i.test(href) && URL.canParse(href) ? (
      <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
    ) : <>{children}</>;
  },
  img({ alt }) {
    return alt ?? null;
  },
  table({ children }) {
    return (
      <div className="chat-markdown-table">
        <table>{children}</table>
      </div>
    );
  },
};

export default function ChatMarkdown({ children }: { children: string }) {
  return (
    <div className="chat-markdown">
      {/* React Markdown renders raw HTML as text by default. */}
      <Markdown components={components} remarkPlugins={[remarkGfm, remarkBreaks]}>
        {children}
      </Markdown>
    </div>
  );
}
