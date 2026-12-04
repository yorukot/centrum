<script lang="ts">
	import { Tabs, type TabsListProps } from 'bits-ui';
	import { cn } from '$lib/utils';

	type Props = TabsListProps & {
		/** `underline` for page sections, `pill` for view switchers. */
		variant?: 'underline' | 'pill';
	};

	let { variant = 'underline', class: className, ref = $bindable(null), ...rest }: Props = $props();
</script>

<Tabs.List
	bind:ref
	data-variant={variant}
	class={cn(
		'group/tabs flex items-center',
		variant === 'underline' ? 'h-10 gap-5 border-b border-border' : 'h-7 gap-1',
		className
	)}
	{...rest}
/>
