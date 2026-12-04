<script lang="ts" module>
	import { cn } from '$lib/utils';

	/** Shared field chrome (Input, Textarea, composite fields). */
	export function fieldClass({
		size = 'md',
		variant = 'default',
		class: className
	}: { size?: 'sm' | 'md'; variant?: 'default' | 'ghost'; class?: string | null } = {}): string {
		return cn(
			'w-full min-w-0 rounded-md text-fg transition-[border-color,box-shadow] duration-100 outline-none placeholder:text-faint disabled:cursor-not-allowed disabled:opacity-50',
			variant === 'default' &&
				'border border-control-border bg-input shadow-xs hover:border-border-strong focus:border-accent focus:ring-3 focus:ring-accent-subtle aria-invalid:border-danger aria-invalid:focus:ring-danger/15',
			variant === 'ghost' && 'border border-transparent bg-transparent',
			size === 'md' ? 'h-8 px-2.5 text-sm' : 'h-7 px-2 text-xs',
			className
		);
	}
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLInputAttributes } from 'svelte/elements';
	import type { IconComponent } from './types';

	type Props = Omit<HTMLInputAttributes, 'size' | 'value'> & {
		value?: string | number | null;
		size?: 'sm' | 'md';
		variant?: 'default' | 'ghost';
		/** Leading icon (e.g. Search). */
		icon?: IconComponent;
		/** Trailing content inside the field (Kbd hint, clear button, unit). */
		trailing?: Snippet;
		invalid?: boolean;
		ref?: HTMLInputElement | null;
		/** Classes for the wrapper (width, margins). */
		class?: string;
		/** Classes for the <input> itself. */
		inputClass?: string;
	};

	let {
		value = $bindable(),
		size = 'md',
		variant = 'default',
		icon: Icon,
		trailing,
		invalid = false,
		ref = $bindable(null),
		type = 'text',
		class: className,
		inputClass,
		...rest
	}: Props = $props();
</script>

<div class={cn('relative flex items-center', className)}>
	{#if Icon}
		<Icon
			class={cn(
				'pointer-events-none absolute text-faint',
				size === 'md' ? 'left-2.5 size-4' : 'left-2 size-3.5'
			)}
		/>
	{/if}
	<input
		bind:this={ref}
		bind:value
		{type}
		aria-invalid={invalid || undefined}
		class={fieldClass({
			size,
			variant,
			class: cn(Icon && (size === 'md' ? 'pl-8' : 'pl-7'), trailing && 'pr-9', inputClass)
		})}
		{...rest}
	/>
	{#if trailing}
		<div class="absolute right-1.5 flex items-center gap-1 text-faint">{@render trailing()}</div>
	{/if}
</div>
