<script lang="ts">
	import { tick } from 'svelte';
	import { ChevronRight, TriangleAlert } from '@lucide/svelte';
	import Kbd from '$lib/components/ui/Kbd.svelte';
	import { cn } from '$lib/utils';

	/**
	 * Collapsible, read-only preview of an agent's AGENTS.md. When copying failed (`manual`),
	 * `selectAll()` expands it and selects the text so the user can press ⌘C.
	 */
	interface Props {
		content: string;
		/** Shown on the toggle row (the text contains a secret). */
		warning?: string;
		expanded?: boolean;
		/** Copying failed: ask for ⌘C / Ctrl+C on the selected text. */
		manual?: boolean;
		label?: string;
		class?: string;
	}

	let {
		content,
		warning,
		expanded = $bindable(false),
		manual = false,
		label = 'AGENTS.md',
		class: className
	}: Props = $props();

	let area = $state<HTMLTextAreaElement | null>(null);

	/** Expand and select the whole text. */
	export async function selectAll(): Promise<void> {
		expanded = true;
		await tick();
		area?.focus({ preventScroll: true });
		area?.select();
		area?.scrollIntoView({ block: 'nearest' });
	}
</script>

<div class={cn('overflow-hidden rounded-md border border-border bg-bg-muted', className)}>
	<button
		type="button"
		class="flex h-8 w-full min-w-0 items-center gap-1.5 px-2.5 text-left text-xs outline-none hover:bg-surface-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-focus"
		aria-expanded={expanded}
		onclick={() => (expanded = !expanded)}
	>
		<ChevronRight
			class={cn('size-3.5 shrink-0 text-faint transition-transform', expanded && 'rotate-90')}
		/>
		<span class="shrink-0 font-mono text-muted">{label}</span>
		<span class="shrink-0 text-faint">{expanded ? 'Hide' : 'Preview'}</span>
		<span class="flex-1"></span>
		{#if warning}
			<span class="flex min-w-0 items-center gap-1 text-fg">
				<TriangleAlert class="size-3.5 shrink-0 text-warning" />
				<span class="truncate">{warning}</span>
			</span>
		{/if}
	</button>
	{#if expanded}
		{#if manual}
			<p
				role="status"
				class="flex flex-wrap items-center gap-1 border-t border-border bg-warning/8 px-3 py-1.5 text-xs text-fg"
			>
				Couldn't copy automatically. The text is selected: press <Kbd keys="mod+c" /> to copy it.
			</p>
		{/if}
		<textarea
			bind:this={area}
			readonly
			value={content}
			spellcheck={false}
			aria-label="{label} text"
			class="block h-64 w-full resize-y border-t border-border bg-transparent px-3 py-2.5 font-mono text-xs leading-[1.6] text-fg outline-none"
		></textarea>
	{/if}
</div>
