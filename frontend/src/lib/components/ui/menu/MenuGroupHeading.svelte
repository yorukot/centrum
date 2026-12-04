<script lang="ts">
	import { DropdownMenu, type DropdownMenuGroupHeadingProps } from 'bits-ui';
	import { cn } from '$lib/utils';
	import { menuHeadingClass } from './styles';

	let {
		class: className,
		ref = $bindable(null),
		...rest
	}: DropdownMenuGroupHeadingProps = $props();
</script>

<DropdownMenu.GroupHeading bind:ref class={cn(menuHeadingClass, className)} {...rest} />
