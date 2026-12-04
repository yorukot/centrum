<script lang="ts">
	import { cn } from '$lib/utils';
	import CopyButton from './CopyButton.svelte';

	interface Props {
		code: string;
		/** Shown in the header (e.g. "bash", "python"). */
		language?: string;
		/** Shown in the header instead of the language (e.g. "AGENTS.md"). */
		filename?: string;
		/** Wrap long lines instead of scrolling horizontally. */
		wrap?: boolean;
		/** Max height in px before scrolling. */
		maxHeight?: number;
		copyable?: boolean;
		class?: string;
	}

	let {
		code,
		language,
		filename,
		wrap = false,
		maxHeight,
		copyable = true,
		class: className
	}: Props = $props();

	const title = $derived(filename ?? language);
</script>

<div
	class={cn(
		'group/code relative overflow-hidden rounded-md border border-border bg-bg-muted',
		className
	)}
>
	{#if title}
		<div class="flex h-8 items-center justify-between border-b border-border pr-1 pl-3">
			<span class="truncate font-mono text-2xs text-muted">{title}</span>
			{#if copyable}<CopyButton value={code} label="Copy code" />{/if}
		</div>
	{:else if copyable}
		<div
			class="absolute top-1 right-1 opacity-0 transition-opacity group-hover/code:opacity-100 focus-within:opacity-100"
		>
			<CopyButton value={code} label="Copy code" class="bg-surface" />
		</div>
	{/if}
	<pre
		class={cn(
			'overflow-auto px-3 py-2.5 font-mono text-xs leading-[1.6] text-fg',
			wrap ? 'break-words whitespace-pre-wrap' : 'whitespace-pre'
		)}
		style:max-height={maxHeight ? `${maxHeight}px` : undefined}><code>{code}</code></pre>
</div>
