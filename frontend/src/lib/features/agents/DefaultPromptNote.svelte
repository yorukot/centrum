<script lang="ts">
	import { NotebookText } from '@lucide/svelte';
	import { cn } from '$lib/utils';
	import { promptHref, type DefaultPromptRef } from '$lib/features/prompts/prompts';

	/**
	 * "Ends with your default prompt: <title>" under an AGENTS.md (nothing without one). Only
	 * the agent's owner sees AGENTS.md, so the owner's default is the viewer's.
	 */
	interface Props {
		prompt: DefaultPromptRef | null | undefined;
		class?: string;
	}

	let { prompt, class: className }: Props = $props();
</script>

{#if prompt}
	<p class={cn('flex min-w-0 items-center gap-1.5 text-xs text-muted', className)}>
		<NotebookText class="size-3.5 shrink-0 text-faint" />
		<span class="shrink-0">Ends with your default prompt:</span>
		<a href={promptHref(prompt.id)} class="min-w-0 truncate font-medium text-fg hover:underline">
			{prompt.title}
		</a>
	</p>
{/if}
