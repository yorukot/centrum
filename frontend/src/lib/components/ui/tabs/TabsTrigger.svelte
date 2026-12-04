<script lang="ts">
	import { Tabs, type TabsTriggerProps, type WithoutChild } from 'bits-ui';
	import type { Snippet } from 'svelte';
	import type { IconComponent } from '../types';
	import { cn } from '$lib/utils';

	type Props = WithoutChild<Omit<TabsTriggerProps, 'children'>> & {
		icon?: IconComponent;
		/** Optional count shown after the label. */
		count?: number;
		children?: Snippet;
	};

	let {
		icon: Icon,
		count,
		class: className,
		ref = $bindable(null),
		children,
		...rest
	}: Props = $props();
</script>

<Tabs.Trigger
	bind:ref
	class={cn(
		'relative inline-flex items-center gap-1.5 text-sm font-medium whitespace-nowrap text-muted transition-colors duration-100 outline-none hover:text-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus disabled:opacity-50 data-[state=active]:text-fg',
		// underline
		'group-data-[variant=underline]/tabs:h-full group-data-[variant=underline]/tabs:after:absolute group-data-[variant=underline]/tabs:after:inset-x-0 group-data-[variant=underline]/tabs:after:-bottom-px group-data-[variant=underline]/tabs:after:h-0.5 group-data-[variant=underline]/tabs:after:rounded-full group-data-[variant=underline]/tabs:data-[state=active]:after:bg-fg',
		// pill
		'group-data-[variant=pill]/tabs:h-7 group-data-[variant=pill]/tabs:rounded-md group-data-[variant=pill]/tabs:border group-data-[variant=pill]/tabs:border-transparent group-data-[variant=pill]/tabs:px-2.5 group-data-[variant=pill]/tabs:text-xs group-data-[variant=pill]/tabs:hover:bg-surface-hover group-data-[variant=pill]/tabs:data-[state=active]:border-border group-data-[variant=pill]/tabs:data-[state=active]:bg-surface-active',
		className
	)}
	{...rest}
>
	{#if Icon}
		<Icon class="size-4" />
	{/if}
	{@render children?.()}
	{#if count !== undefined}
		<span class="tabular text-xs font-normal text-faint">{count}</span>
	{/if}
</Tabs.Trigger>
