<script lang="ts">
	import { ContextMenu, type ContextMenuContentProps } from 'bits-ui';
	import { cn } from '$lib/utils';
	import { menuContentClass } from '../menu/styles';

	let { class: className, ref = $bindable(null), ...rest }: ContextMenuContentProps = $props();
</script>

<ContextMenu.Portal>
	<ContextMenu.Content bind:ref class={cn(menuContentClass, className)} {...rest} />
</ContextMenu.Portal>
