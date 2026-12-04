<script lang="ts" module>
	import type { Snippet } from 'svelte';
	import type { ClassValue, HTMLAnchorAttributes, HTMLButtonAttributes } from 'svelte/elements';
	import type { IconComponent } from './types';
	import { cn } from '$lib/utils';

	export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger';
	export type ButtonSize = 'xs' | 'sm' | 'md';

	const base =
		'relative inline-flex shrink-0 select-none items-center justify-center whitespace-nowrap rounded-md font-medium transition-[color,background-color,box-shadow] duration-100 disabled:pointer-events-none disabled:opacity-50 aria-disabled:pointer-events-none aria-disabled:opacity-50';

	const variants: Record<ButtonVariant, string> = {
		primary: 'bg-accent text-accent-fg shadow-xs hover:bg-accent-hover',
		secondary:
			'border border-control-border bg-control text-fg shadow-xs hover:overlay-hover active:overlay-active data-[state=open]:overlay-active',
		ghost:
			'text-muted hover:bg-surface-hover hover:text-fg active:bg-surface-active data-[state=open]:bg-surface-active data-[state=open]:text-fg',
		danger: 'bg-danger-solid text-danger-fg shadow-xs hover:bg-danger-hover'
	};

	const sizes: Record<ButtonSize, string> = {
		xs: 'h-6 gap-1 px-1.5 text-xs',
		sm: 'h-7 gap-1.5 px-2.5 text-xs',
		md: 'h-8 gap-1.5 px-3 text-sm'
	};

	const iconOnlySizes: Record<ButtonSize, string> = {
		xs: 'size-6',
		sm: 'size-7',
		md: 'size-8'
	};

	/** Button classes, reusable for elements that must look like a button. */
	export function buttonClass({
		variant = 'secondary',
		size = 'md',
		iconOnly = false,
		class: className
	}: {
		variant?: ButtonVariant;
		size?: ButtonSize;
		iconOnly?: boolean;
		class?: ClassValue | null;
	} = {}): string {
		return cn(base, variants[variant], iconOnly ? iconOnlySizes[size] : sizes[size], className);
	}

	export type ButtonProps = Omit<HTMLButtonAttributes, 'children'> &
		Omit<HTMLAnchorAttributes, 'children' | 'type'> & {
			variant?: ButtonVariant;
			size?: ButtonSize;
			/** Leading icon. With no children the button becomes a square icon button (give it `aria-label` or `tooltip`). */
			icon?: IconComponent;
			/** Trailing icon (e.g. ChevronDown for menus). */
			iconRight?: IconComponent;
			/** Shows a spinner in place of the icon and disables the button. */
			loading?: boolean;
			/** Tooltip text; also becomes the accessible name of icon-only buttons. */
			tooltip?: string;
			tooltipSide?: 'top' | 'right' | 'bottom' | 'left';
			/** Keyboard hint: shown in the tooltip, or inline when there is no tooltip. */
			shortcut?: string;
			/** Render as a link. */
			href?: string;
			ref?: HTMLElement | null;
			children?: Snippet;
		};
</script>

<script lang="ts">
	import { mergeProps } from 'bits-ui';
	import Kbd from './Kbd.svelte';
	import Spinner from './Spinner.svelte';
	import Tooltip from './Tooltip.svelte';

	let {
		variant = 'secondary',
		size = 'md',
		icon: Icon,
		iconRight: IconRight,
		loading = false,
		tooltip,
		tooltipSide = 'top',
		shortcut,
		href,
		type = 'button',
		disabled = false,
		class: className,
		ref = $bindable(null),
		children,
		...rest
	}: ButtonProps = $props();

	const iconOnly = $derived(!children && (!!Icon || loading));
	const classes = $derived(buttonClass({ variant, size, iconOnly, class: className }));
	const iconClass = $derived(size === 'xs' ? 'size-3.5' : 'size-4');
	const label = $derived(iconOnly && tooltip && !rest['aria-label'] ? tooltip : undefined);
</script>

{#snippet content()}
	{#if loading}
		<Spinner size={size === 'xs' ? 14 : 16} class="text-current opacity-80" />
	{:else if Icon}
		<Icon class={iconClass} />
	{/if}
	{#if children}
		<span class="truncate">{@render children()}</span>
	{/if}
	{#if shortcut && !tooltip}
		<Kbd
			keys={shortcut}
			variant="subtle"
			class={cn(
				'ml-0.5',
				(variant === 'primary' || variant === 'danger') &&
					'[&_span]:bg-white/18 [&_span]:text-current'
			)}
		/>
	{/if}
	{#if IconRight}
		<IconRight class={cn(iconClass, '-mr-0.5 text-faint')} />
	{/if}
{/snippet}

{#snippet element(extra: Record<string, unknown>)}
	{#if href}
		<a
			bind:this={ref}
			{href}
			class={classes}
			aria-disabled={disabled || undefined}
			aria-label={label}
			{...mergeProps(rest, extra)}
		>
			{@render content()}
		</a>
	{:else}
		<button
			bind:this={ref}
			{type}
			class={classes}
			disabled={disabled || loading}
			aria-busy={loading || undefined}
			aria-label={label}
			{...mergeProps(rest, extra)}
		>
			{@render content()}
		</button>
	{/if}
{/snippet}

{#if tooltip}
	<Tooltip content={tooltip} {shortcut} side={tooltipSide}>
		{#snippet trigger({ props })}
			{@render element(props)}
		{/snippet}
	</Tooltip>
{:else}
	{@render element({})}
{/if}
