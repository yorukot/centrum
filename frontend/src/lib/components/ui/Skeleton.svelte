<script lang="ts">
	import { cn } from '$lib/utils';

	interface Props {
		/** Size it with classes, e.g. "h-4 w-32" or "size-5 rounded-full". */
		class?: string;
	}

	let { class: className }: Props = $props();
</script>

<div
	aria-hidden="true"
	class={cn('h-4 animate-shimmer rounded-sm bg-surface-active', className)}
></div>
