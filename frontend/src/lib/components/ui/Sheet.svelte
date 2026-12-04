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
		title: string;
		description?: string;
		/** Panel width in px. Default 440. */
		width?: number;
		trigger?: Snippet<[{ props: Record<string, unknown> }]>;
		/** Extra header actions, left of the close button. */
		actions?: Snippet;
		children?: Snippet;
		footer?: Snippet;
		class?: string;
	}

	let {
		open = $bindable(false),
		onOpenChange,
		title,
		description,
		width = 440,
		trigger,
		actions,
		children,
		footer,
		class: className
	}: Props = $props();

	useShortcutScope('modal', () => open);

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
		<Dialog.Overlay class="fixed inset-0 z-50 animate-fade-in bg-overlay/60" />
		<Dialog.Content
			bind:ref={contentEl}
			onOpenAutoFocus={(e) => focusFirstField(e, contentEl)}
			tabindex={-1}
			style="width: min({width}px, calc(100vw - 1rem))"
			class={cn(
				'fixed inset-y-2 right-2 z-50 flex animate-sheet-in flex-col rounded-xl border border-border bg-surface text-fg shadow-dialog outline-none',
				className
			)}
		>
			<header class="flex h-header shrink-0 items-center gap-2 border-b border-border pr-2 pl-4">
				<div class="min-w-0 flex-1">
					<Dialog.Title class="truncate text-sm font-medium">{title}</Dialog.Title>
					{#if description}
						<Dialog.Description class="sr-only">{description}</Dialog.Description>
					{/if}
				</div>
				{@render actions?.()}
				<Dialog.Close>
					{#snippet child({ props })}
						<Button
							{...props}
							data-state={undefined}
							variant="ghost"
							size="sm"
							icon={X}
							aria-label="Close"
						/>
					{/snippet}
				</Dialog.Close>
			</header>
			<div class="min-h-0 flex-1 overflow-y-auto p-4">
				{@render children?.()}
			</div>
			{#if footer}
				<footer class="flex items-center justify-end gap-2 border-t border-border px-4 py-3">
					{@render footer()}
				</footer>
			{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
