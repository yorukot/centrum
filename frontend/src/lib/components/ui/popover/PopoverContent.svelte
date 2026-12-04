<script lang="ts">
	import { Popover, type PopoverContentProps } from 'bits-ui';
	import { cn } from '$lib/utils';

	let {
		class: className,
		ref = $bindable(null),
		sideOffset = 4,
		align = 'start',
		...rest
	}: PopoverContentProps = $props();
</script>

<Popover.Portal>
	<Popover.Content
		bind:ref
		{sideOffset}
		{align}
		class={cn(
			'z-50 w-72 animate-pop-in rounded-lg border border-border bg-surface p-3 text-sm text-fg shadow-popover outline-none',
			className
		)}
		{...rest}
	/>
</Popover.Portal>
