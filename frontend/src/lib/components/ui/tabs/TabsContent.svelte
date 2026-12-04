<script lang="ts">
	import { Tabs, type TabsContentProps } from 'bits-ui';
	import { cn } from '$lib/utils';

	let { class: className, ref = $bindable(null), ...rest }: TabsContentProps = $props();
</script>

<Tabs.Content bind:ref class={cn('outline-none', className)} {...rest} />
