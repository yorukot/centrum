<script lang="ts">
	import { Minus, Plus } from '@lucide/svelte';
	import { cn } from '$lib/utils';

	/** A whole number between `min` and `max`: type it, or step it with − and +. */
	interface Props {
		value?: number;
		min?: number;
		max?: number;
		/** Accessible name, e.g. "Workers for Baby SQLi". */
		label: string;
		size?: 'xs' | 'sm';
		id?: string;
		class?: string;
	}

	let {
		value = $bindable(1),
		min = 1,
		max = 99,
		label,
		size = 'sm',
		id,
		class: className
	}: Props = $props();

	function set(next: number) {
		value = Math.min(max, Math.max(min, Math.round(next)));
	}

	function commit(event: Event & { currentTarget: HTMLInputElement }) {
		const typed = Number(event.currentTarget.value);
		if (event.currentTarget.value.trim() !== '' && Number.isFinite(typed)) set(typed);
		// Show the clamped value even when it did not change.
		event.currentTarget.value = String(value);
	}

	const step =
		'grid h-full w-6 shrink-0 place-items-center text-muted outline-none hover:text-fg focus-visible:text-fg disabled:pointer-events-none disabled:opacity-40';
</script>

<div
	role="group"
	aria-label={label}
	class={cn(
		'inline-flex shrink-0 items-center rounded-md border border-control-border bg-input shadow-xs focus-within:border-accent focus-within:ring-3 focus-within:ring-accent-subtle',
		size === 'sm' ? 'h-7' : 'h-6',
		className
	)}
>
	<button
		type="button"
		class={step}
		aria-label="Fewer"
		tabindex={-1}
		disabled={value <= min}
		onclick={() => set(value - 1)}
	>
		<Minus class="size-3" />
	</button>
	<input
		{id}
		type="number"
		inputmode="numeric"
		{min}
		{max}
		step={1}
		{value}
		aria-label={label}
		class="w-7 [appearance:textfield] bg-transparent text-center tabular text-xs text-fg outline-none [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
		onchange={commit}
		onkeydown={(e) => {
			if (e.key === 'Enter') commit(e);
		}}
	/>
	<button
		type="button"
		class={step}
		aria-label="More"
		tabindex={-1}
		disabled={value >= max}
		onclick={() => set(value + 1)}
	>
		<Plus class="size-3" />
	</button>
</div>
