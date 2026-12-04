<script lang="ts">
	import { Download } from '@lucide/svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import CopyButton from '$lib/components/ui/CopyButton.svelte';
	import { cn } from '$lib/utils';
	import { downloadText } from './agents';

	/** AGENTS.md content with copy and download (filename defaults to AGENTS.md). */
	interface Props {
		content: string;
		filename?: string;
		maxHeight?: number;
		class?: string;
	}

	let { content, filename = 'AGENTS.md', maxHeight = 360, class: className }: Props = $props();
</script>

<div class={cn('overflow-hidden rounded-md border border-border bg-bg-muted', className)}>
	<div class="flex h-8 items-center gap-1 border-b border-border pr-1 pl-3">
		<span class="min-w-0 flex-1 truncate font-mono text-2xs text-muted">{filename}</span>
		<CopyButton value={content} label="Copy {filename}" toastMessage="{filename} copied" />
		<Button
			variant="ghost"
			size="xs"
			icon={Download}
			tooltip="Download {filename}"
			onclick={() => downloadText(filename, content)}
		/>
	</div>
	<pre
		class="overflow-auto px-3 py-2.5 font-mono text-xs leading-[1.6] break-words whitespace-pre-wrap text-fg"
		style:max-height="{maxHeight}px"><code>{content}</code></pre>
</div>
