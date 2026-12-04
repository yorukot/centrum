<script lang="ts">
	import { DropdownMenu, type DropdownMenuContentProps } from 'bits-ui';
	import { cn } from '$lib/utils';
	import { menuContentClass } from '../menu/styles';

	let {
		class: className,
		ref = $bindable(null),
		sideOffset = 4,
		align = 'start',
		...rest
	}: DropdownMenuContentProps = $props();
</script>

<DropdownMenu.Portal>
	<DropdownMenu.Content
		bind:ref
		{sideOffset}
		{align}
		class={cn(menuContentClass, className)}
		{...rest}
	/>
</DropdownMenu.Portal>
