<script lang="ts">
	import { PanelLeft } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import { sidebar } from '$lib/stores/sidebar.svelte';
	import { cn } from '$lib/utils';
	import Breadcrumbs, { type Crumb } from './Breadcrumbs.svelte';

	interface Props {
		/** Breadcrumb trail; the last item is the current page. */
		breadcrumbs?: Crumb[];
		/** Replaces the breadcrumbs (custom title area). */
		title?: Snippet;
		/** Contextual actions on the right (buttons, menus). */
		actions?: Snippet;
		class?: string;
	}

	let { breadcrumbs = [], title, actions, class: className }: Props = $props();
</script>

<header
	class={cn(
		'flex h-header shrink-0 items-center gap-1 border-b border-border pr-2 pl-2',
		className
	)}
>
	<!-- Wide screens always show the sidebar or its rail (which has the expand button). -->
	{#if sidebar.narrow && !sidebar.mobileOpen}
		<Button
			variant="ghost"
			size="sm"
			icon={PanelLeft}
			tooltip="Show sidebar"
			shortcut="["
			tooltipSide="bottom"
			onclick={() => sidebar.toggle()}
		/>
	{/if}
	<div class="flex min-w-0 flex-1 items-center">
		{#if title}
			{@render title()}
		{:else}
			<Breadcrumbs items={breadcrumbs} />
		{/if}
	</div>
	{#if actions}
		<div class="flex shrink-0 items-center gap-1">{@render actions()}</div>
	{/if}
</header>
