import MarkdownIt from 'markdown-it';

const md = new MarkdownIt({
  html: false,
  breaks: true,
  linkify: true,
  typographer: false,
});

function isSafeLink(href: string): boolean {
  if (!href || /[\u0000-\u0020\u007f]/.test(href)) return false;
  if (/^https?:\/\//i.test(href)) return true;
  if (href.startsWith('/api/conversations/')) return true;
  return false;
}

md.validateLink = isSafeLink;

md.renderer.rules.link_open = (tokens, idx, options, _env, self) => {
  tokens[idx]!.attrSet('target', '_blank');
  tokens[idx]!.attrSet('rel', 'noopener noreferrer');
  return self.renderToken(tokens, idx, options);
};

const defaultImageRenderer =
  md.renderer.rules.image ||
  ((tokens, idx, options, _env, self) => self.renderToken(tokens, idx, options));

md.renderer.rules.image = (tokens, idx, options, env, self) => {
  const token = tokens[idx]!;
  token.attrSet('loading', 'lazy');
  token.attrSet('class', 'kb-md-img');
  const src = String(token.attrGet('src') || '');
  const rendered = defaultImageRenderer(tokens, idx, options, env, self);
  if (src && isSafeLink(src)) {
    return `<a href="${md.utils.escapeHtml(src)}" target="_blank" rel="noopener noreferrer" class="kb-md-img-link">${rendered}</a>`;
  }
  return rendered;
};

/**
 * Rewrites safe workspace-relative markdown image paths like `![](poster/out.jpg)`
 * into `/api/conversations/{id}/file?raw=1&path=...` so Bot-generated images render inline.
 */
function rewriteRelativeImages(source: string, conversationId?: string): string {
  if (!conversationId || !source.includes('![')) return source;
  return source.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (full, alt: string, rawPath: string) => {
    const cleaned = rawPath.trim().replace(/^<|>$/g, '');
    if (
      !cleaned ||
      /^https?:\/\//i.test(cleaned) ||
      /^data:/i.test(cleaned) ||
      /^javascript:/i.test(cleaned) ||
      cleaned.startsWith('/') ||
      cleaned.includes('..')
    ) {
      return full;
    }
    const rel = cleaned.replace(/^\.\//, '');
    const url = `/api/conversations/${encodeURIComponent(conversationId)}/file?raw=1&path=${encodeURIComponent(rel)}`;
    return `![${alt}](${url})`;
  });
}

export function renderMarkdown(source: string, conversationId?: string): string {
  const prepared = rewriteRelativeImages(source || '', conversationId);
  return md.render(prepared);
}

export function formatTimeShort(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  const pad = (n: number) => String(n).padStart(2, '0');
  if (sameDay) {
    return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }
  return `${pad(d.getMonth() + 1)}/${pad(d.getDate())}`;
}

const WEEKDAYS_ZH = ['日', '一', '二', '三', '四', '五', '六'];

/** Formats centered Grok Bot chat divider timestamp: e.g. `12月6日周六 21:23` */
export function formatChatDateDivider(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  const time = `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  if (sameDay) {
    return `今天 ${time}`;
  }
  const month = d.getMonth() + 1;
  const day = d.getDate();
  const wk = WEEKDAYS_ZH[d.getDay()];
  if (d.getFullYear() !== now.getFullYear()) {
    return `${d.getFullYear()}年${month}月${day}日周${wk} ${time}`;
  }
  return `${month}月${day}日周${wk} ${time}`;
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
