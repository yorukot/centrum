<script lang="ts">
	import { DropdownMenu, type DropdownMenuSubContentProps } from 'bits-ui';
	import { cn } from '$lib/utils';
	import { menuContentClass } from './styles';

	let {
		class: className,
		ref = $bindable(null),
		sideOffset = 6,
		...rest
	}: DropdownMenuSubContentProps = $props();
</script>

<DropdownMenu.Portal>
	<DropdownMenu.SubContent
		bind:ref
		{sideOffset}
		class={cn(menuContentClass, className)}
		{...rest}
	/>
</DropdownMenu.Portal>
