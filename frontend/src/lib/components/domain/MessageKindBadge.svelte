<script lang="ts">
	import type { MessageKind } from '$lib/types/domain';
	import { MESSAGE_KIND_LABEL } from '$lib/types/domain';
	import { cn } from '$lib/utils';
	import { MESSAGE_KIND_ICON } from './messageKind';

	interface Props {
		kind: MessageKind;
		size?: 'sm' | 'md';
		/** Discussion is the default kind; hide its badge to reduce noise. */
		hideDiscussion?: boolean;
		class?: string;
	}

	let { kind, size = 'sm', hideDiscussion = false, class: className }: Props = $props();

	const Icon = $derived(MESSAGE_KIND_ICON[kind]);
	const color = $derived(`var(--kind-${kind})`);
</script>

{#if !(hideDiscussion && kind === 'discussion')}
	<span
		class={cn(
			'inline-flex shrink-0 items-center gap-1 rounded-full font-medium whitespace-nowrap text-fg',
			size === 'sm' ? 'h-5 pr-2 pl-1.5 text-2xs' : 'h-6 pr-2.5 pl-2 text-xs',
			className
		)}
		style:background-color="color-mix(in oklch, {color} 14%, transparent)"
	>
		<Icon class={size === 'sm' ? 'size-3' : 'size-3.5'} style="color: {color}" />
		{MESSAGE_KIND_LABEL[kind]}
	</span>
{/if}
