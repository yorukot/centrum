import DOMPurify from 'dompurify';
import { Marked } from 'marked';

/**
 * Markdown → sanitized HTML. GFM (tables, task lists, strikethrough, autolinks),
 * single newlines become <br> (chat-style). Every link opens in a new tab with
 * rel="noopener noreferrer nofollow". Inline styles, scripts, iframes and forms
 * are stripped.
 */
const marked = new Marked({ gfm: true, breaks: true, async: false });

let hooked = false;
function ensureHooks() {
	if (hooked) return;
	hooked = true;
	DOMPurify.addHook('afterSanitizeAttributes', (node) => {
		if (node.tagName === 'A') {
			const href = node.getAttribute('href') ?? '';
			// In-app anchors (#section) stay in the tab; everything else opens safely.
			if (!href.startsWith('#')) {
				node.setAttribute('target', '_blank');
				node.setAttribute('rel', 'noopener noreferrer nofollow');
			}
		}
		if (node.tagName === 'INPUT') {
			node.setAttribute('disabled', '');
		}
	});
}

export function renderMarkdown(source: string): string {
	ensureHooks();
	const html = marked.parse(source ?? '') as string;
	return DOMPurify.sanitize(html, {
		USE_PROFILES: { html: true },
		FORBID_TAGS: ['style', 'iframe', 'form', 'button', 'select', 'textarea', 'object', 'embed'],
		FORBID_ATTR: ['style', 'class', 'id']
	});
}
