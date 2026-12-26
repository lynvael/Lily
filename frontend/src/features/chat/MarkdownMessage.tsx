import { memo, type ComponentProps } from "react";
import Markdown, { type Components } from "react-markdown";
import rehypeHighlight from "rehype-highlight";
import remarkGfm from "remark-gfm";
import {
  MarkdownBlockquote,
  MarkdownCode,
  MarkdownDel,
  MarkdownH1,
  MarkdownH2,
  MarkdownH3,
  MarkdownH4,
  MarkdownH5,
  MarkdownH6,
  MarkdownHr,
  MarkdownImage,
  MarkdownInput,
  MarkdownLink,
  MarkdownListItem,
  MarkdownOrderedList,
  MarkdownParagraph,
  MarkdownPre,
  MarkdownStrong,
  MarkdownTable,
  MarkdownTableCell,
  MarkdownTableHead,
  MarkdownTableHeaderCell,
  MarkdownUnorderedList,
} from "./markdownComponents";
import { markdownUrlTransform } from "./markdownStream";

type MarkdownProps = ComponentProps<typeof Markdown>;

const remarkPlugins = [remarkGfm] satisfies NonNullable<MarkdownProps["remarkPlugins"]>;
const rehypePlugins = [[rehypeHighlight, { detect: false }]] satisfies NonNullable<
  MarkdownProps["rehypePlugins"]
>;

const markdownComponents: Components = {
  p: MarkdownParagraph,
  h1: MarkdownH1,
  h2: MarkdownH2,
  h3: MarkdownH3,
  h4: MarkdownH4,
  h5: MarkdownH5,
  h6: MarkdownH6,
  ul: MarkdownUnorderedList,
  ol: MarkdownOrderedList,
  li: MarkdownListItem,
  blockquote: MarkdownBlockquote,
  hr: MarkdownHr,
  strong: MarkdownStrong,
  del: MarkdownDel,
  code: MarkdownCode,
  pre: MarkdownPre,
  a: MarkdownLink,
  img: MarkdownImage,
  table: MarkdownTable,
  thead: MarkdownTableHead,
  th: MarkdownTableHeaderCell,
  td: MarkdownTableCell,
  input: MarkdownInput,
};

export const MarkdownMessage = memo(function MarkdownMessage({ content }: { content: string }) {
  return (
    <div className="markdown-message min-w-0 text-sm leading-relaxed break-words">
      <Markdown
        remarkPlugins={remarkPlugins}
        rehypePlugins={rehypePlugins}
        components={markdownComponents}
        skipHtml
        urlTransform={markdownUrlTransform}
      >
        {content}
      </Markdown>
    </div>
  );
});
