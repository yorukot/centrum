<script lang="ts">
	import { Dialog } from 'bits-ui';
	import { X } from '@lucide/svelte';
	import type { Snippet } from 'svelte';
	import { useShortcutScope } from '$lib/keyboard/shortcuts.svelte';
	import { cn, focusFirstField } from '$lib/utils';
	import Button from './Button.svelte';

	interface Props {
		open?: boolean;
		onOpenChange?: (open: boolean) => void;
		/** Accessible title, shown in the header. */
		title: string;
		/** Hide the visual header (title stays available to screen readers). */
		hideHeader?: boolean;
		description?: string;
		size?: 'sm' | 'md' | 'lg';
		/** Optional trigger; spread `props` onto a Button. */
		trigger?: Snippet<[{ props: Record<string, unknown> }]>;
		children?: Snippet;
		/** Right-aligned footer actions. */
		footer?: Snippet;
		/** Close when clicking the backdrop. Default true. */
		dismissible?: boolean;
		/** Called when the dialog opens: return/prevent to control initial focus. */
		onOpenAutoFocus?: (event: Event) => void;
		class?: string;
	}

	let {
		open = $bindable(false),
		onOpenChange,
		title,
		hideHeader = false,
		description,
		size = 'md',
		trigger,
		children,
		footer,
		dismissible = true,
		onOpenAutoFocus,
		class: className
	}: Props = $props();

	// While open, app-level shortcuts (j/k, g-chords…) are suspended.
	useShortcutScope('modal', () => open);

	const widths = { sm: 'max-w-[400px]', md: 'max-w-[520px]', lg: 'max-w-[680px]' } as const;

	let contentEl = $state<HTMLElement | null>(null);
</script>

<Dialog.Root bind:open {onOpenChange}>
	{#if trigger}
		<Dialog.Trigger>
			{#snippet child({ props })}
				{@render trigger({ props })}
			{/snippet}
		</Dialog.Trigger>
	{/if}
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 animate-fade-in bg-overlay" />
		<Dialog.Content
			bind:ref={contentEl}
			onOpenAutoFocus={(e) =>
				onOpenAutoFocus ? onOpenAutoFocus(e) : focusFirstField(e, contentEl)}
			tabindex={-1}
			interactOutsideBehavior={dismissible ? 'close' : 'ignore'}
			class={cn(
				'fixed top-[12vh] left-1/2 z-50 flex max-h-[76vh] w-[calc(100vw-2rem)] -translate-x-1/2 animate-dialog-in flex-col rounded-xl border border-border bg-surface text-fg shadow-dialog outline-none',
				widths[size],
				className
			)}
		>
			{#if hideHeader}
				<Dialog.Title class="sr-only">{title}</Dialog.Title>
				{#if description}<Dialog.Description class="sr-only">{description}</Dialog.Description>{/if}
			{:else}
				<header class="flex items-start gap-3 px-5 pt-4 pb-1">
					<div class="min-w-0 flex-1">
						<Dialog.Title class="text-base font-semibold tracking-[-0.006em]">{title}</Dialog.Title>
						{#if description}
							<Dialog.Description class="mt-1 text-sm text-muted">{description}</Dialog.Description>
						{/if}
					</div>
					<Dialog.Close>
						{#snippet child({ props })}
							<!-- Drop data-state: "open" here means the dialog, not a pressed trigger. -->
							<Button
								{...props}
								data-state={undefined}
								variant="ghost"
								size="xs"
								icon={X}
								aria-label="Close"
								class="-mr-1.5"
							/>
						{/snippet}
					</Dialog.Close>
				</header>
			{/if}
			{#if children}
				<div class="min-h-0 flex-1 overflow-y-auto px-5 py-3">
					{@render children()}
				</div>
			{/if}
			{#if footer}
				<footer class="flex items-center justify-end gap-2 border-t border-border px-5 py-3">
					{@render footer()}
				</footer>
			{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
