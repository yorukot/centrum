<script lang="ts">
	import { Separator, type SeparatorRootProps } from 'bits-ui';
	import { cn } from '$lib/utils';

	let {
		orientation = 'horizontal',
		decorative = true,
		class: className,
		ref = $bindable(null),
		...rest
	}: SeparatorRootProps = $props();
</script>

<Separator.Root
	bind:ref
	{orientation}
	{decorative}
	class={cn(
		'shrink-0 bg-border',
		orientation === 'horizontal' ? 'h-px w-full' : 'h-full w-px self-stretch',
		className
	)}
	{...rest}
/>
