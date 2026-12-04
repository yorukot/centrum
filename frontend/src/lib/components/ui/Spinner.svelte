<script lang="ts">
	import { cn } from '$lib/utils';

	interface Props {
		/** Pixel size. Default 16 (matches icons). */
		size?: number;
		/** Accessible label announced to screen readers. */
		label?: string;
		class?: string;
	}

	let { size = 16, label = 'Loading', class: className }: Props = $props();
</script>

<svg
	role="status"
	aria-label={label}
	class={cn('shrink-0 animate-spin text-muted', className)}
	width={size}
	height={size}
	viewBox="0 0 16 16"
	fill="none"
>
	<circle cx="8" cy="8" r="6.25" stroke="currentColor" stroke-opacity="0.22" stroke-width="1.5" />
	<path
		d="M14.25 8A6.25 6.25 0 0 0 8 1.75"
		stroke="currentColor"
		stroke-width="1.5"
		stroke-linecap="round"
	/>
</svg>
