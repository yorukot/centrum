<script lang="ts">
	import { DropdownMenu, type DropdownMenuSeparatorProps } from 'bits-ui';
	import { cn } from '$lib/utils';
	import { menuSeparatorClass } from './styles';

	let { class: className, ref = $bindable(null), ...rest }: DropdownMenuSeparatorProps = $props();
</script>

<DropdownMenu.Separator bind:ref class={cn(menuSeparatorClass, className)} {...rest} />
