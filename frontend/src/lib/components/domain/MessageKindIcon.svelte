<script lang="ts">
	import type { MessageKind } from '$lib/types/domain';
	import { MESSAGE_KIND_LABEL } from '$lib/types/domain';
	import { cn } from '$lib/utils';
	import { MESSAGE_KIND_ICON } from './messageKind';

	interface Props {
		kind: MessageKind;
		size?: number;
		class?: string;
	}

	let { kind, size = 16, class: className }: Props = $props();

	const Icon = $derived(MESSAGE_KIND_ICON[kind]);
</script>

<span class={cn('inline-flex shrink-0', className)} style:color="var(--kind-{kind})">
	<Icon {size} aria-label={MESSAGE_KIND_LABEL[kind]} role="img" />
</span>
