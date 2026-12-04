<script lang="ts">
	import { CircleAlert, CircleCheck, Info, TriangleAlert, X } from '@lucide/svelte';
	import { cn } from '$lib/utils';
	import Spinner from '../Spinner.svelte';
	import { toastStore, type ToastTone } from './toast.svelte';

	const icons = {
		success: { icon: CircleCheck, class: 'text-success' },
		error: { icon: CircleAlert, class: 'text-danger' },
		warning: { icon: TriangleAlert, class: 'text-warning' },
		info: { icon: Info, class: 'text-info' }
	} as const;

	const iconFor = (tone: ToastTone) => (tone in icons ? icons[tone as keyof typeof icons] : null);
</script>

<section
	aria-label="Notifications"
	class="pointer-events-none fixed right-4 bottom-4 z-[60] flex w-[min(360px,calc(100vw-2rem))] flex-col gap-2"
	onpointerenter={() => toastStore.pause()}
	onpointerleave={() => toastStore.resume()}
>
	{#each toastStore.items as item (item.id)}
		{@const tone = iconFor(item.tone)}
		<div
			role={item.tone === 'error' ? 'alert' : 'status'}
			aria-live={item.tone === 'error' ? 'assertive' : 'polite'}
			class="group pointer-events-auto flex animate-toast-in items-start gap-2.5 rounded-lg border border-border bg-surface py-2.5 pr-2 pl-3 text-sm shadow-popover"
		>
			<span class="mt-0.5 flex">
				{#if item.tone === 'loading'}
					<Spinner size={16} />
				{:else if tone}
					<tone.icon class={cn('size-4', tone.class)} />
				{/if}
			</span>
			<div class="min-w-0 flex-1">
				<p class="font-medium text-fg">{item.title}</p>
				{#if item.description}
					<p class="mt-0.5 text-xs break-words text-muted">{item.description}</p>
				{/if}
			</div>
			{#if item.action}
				{@const action = item.action}
				<button
					type="button"
					class="h-6 shrink-0 rounded-md px-2 text-xs font-medium text-accent-text hover:bg-surface-hover"
					onclick={() => {
						action.onClick();
						toastStore.dismiss(item.id);
					}}
				>
					{action.label}
				</button>
			{/if}
			<button
				type="button"
				aria-label="Dismiss notification"
				class="grid size-6 shrink-0 place-items-center rounded-md text-faint opacity-0 group-hover:opacity-100 hover:bg-surface-hover hover:text-fg focus-visible:opacity-100"
				onclick={() => toastStore.dismiss(item.id)}
			>
				<X class="size-3.5" />
			</button>
		</div>
	{/each}
</section>
