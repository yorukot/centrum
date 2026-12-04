<script lang="ts">
	import { tick } from 'svelte';
	import { cn, copyText, renderMarkdown } from '$lib/utils';

	interface Props {
		/** Markdown source (GFM). Rendered with marked and sanitized with DOMPurify. */
		content: string;
		/** Add copy buttons to fenced code blocks. Default true. */
		copyCode?: boolean;
		class?: string;
	}

	let { content, copyCode = true, class: className }: Props = $props();

	const html = $derived(renderMarkdown(content));

	// Progressive enhancement: a copy button on every <pre> (payloads, flags, commands).
	function codeCopy(node: HTMLElement) {
		if (!copyCode) return;
		void html; // re-run when the content changes
		const buttons: HTMLButtonElement[] = [];
		let cancelled = false;
		void tick().then(() => {
			if (cancelled) return;
			node.querySelectorAll('pre').forEach((pre) => {
				const button = document.createElement('button');
				button.type = 'button';
				button.className = 'md-copy';
				button.textContent = 'Copy';
				button.setAttribute('aria-label', 'Copy code');
				button.addEventListener('click', async () => {
					const ok = await copyText(pre.querySelector('code')?.textContent ?? '');
					button.textContent = ok ? 'Copied' : 'Failed';
					setTimeout(() => (button.textContent = 'Copy'), 1500);
				});
				pre.appendChild(button);
				buttons.push(button);
			});
		});
		return () => {
			cancelled = true;
			buttons.forEach((b) => b.remove());
		};
	}
</script>

<div class={cn('markdown', className)} {@attach codeCopy}>{@html html}</div>
