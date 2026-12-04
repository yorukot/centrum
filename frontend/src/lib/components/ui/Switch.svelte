<script lang="ts">
	import { Switch, type SwitchRootProps, type WithoutChildrenOrChild } from 'bits-ui';
	import { cn } from '$lib/utils';

	type Props = WithoutChildrenOrChild<SwitchRootProps> & {
		/** Visible label to the right. */
		label?: string;
	};

	let {
		checked = $bindable(false),
		ref = $bindable(null),
		label,
		class: className,
		...rest
	}: Props = $props();
</script>

{#snippet control()}
	<Switch.Root
		bind:ref
		bind:checked
		class={cn(
			'group inline-flex h-4 w-7 shrink-0 items-center rounded-full border border-transparent p-px transition-colors duration-150 disabled:opacity-50 data-[state=checked]:bg-accent data-[state=unchecked]:bg-border-strong',
			className
		)}
		{...rest}
	>
		<Switch.Thumb
			class="pointer-events-none block size-3 rounded-full bg-white shadow-[0_1px_2px_oklch(0_0_0/0.25)] transition-transform duration-150 data-[state=checked]:translate-x-3"
		/>
	</Switch.Root>
{/snippet}

{#if label}
	<label class="inline-flex cursor-default items-center gap-2 text-sm text-fg select-none">
		{@render control()}
		{label}
	</label>
{:else}
	{@render control()}
{/if}
