<script lang="ts">
	/** A miniature of the app shell rendered in a fixed theme (tokens are scoped by data-theme). */
	let { theme }: { theme: 'light' | 'dark' } = $props();
</script>

<div data-theme={theme} class="flex h-full w-full bg-bg-subtle p-1.5 pl-0" aria-hidden="true">
	<div class="flex w-[30%] flex-col gap-1 px-1.5 pt-1">
		<div class="mb-1 flex items-center gap-1">
			<span class="size-2 rounded-[2px] bg-accent"></span>
			<span class="h-1 w-6 rounded-full bg-border-strong"></span>
		</div>
		<span class="h-1 w-full rounded-full bg-surface-active"></span>
		<span class="h-1 w-3/4 rounded-full bg-border"></span>
		<span class="h-1 w-4/5 rounded-full bg-border"></span>
		<span class="h-1 w-2/3 rounded-full bg-border"></span>
	</div>
	<div class="flex flex-1 flex-col gap-1.5 rounded-[3px] border border-border bg-bg p-1.5">
		<span class="h-1 w-1/3 rounded-full bg-border-strong"></span>
		{#each [0, 1, 2, 3] as i (i)}
			<div class="flex items-center gap-1">
				<span
					class="size-1.5 rounded-full border border-current"
					style:color={i === 0
						? 'var(--status-in-progress)'
						: i === 3
							? 'var(--status-solved)'
							: 'var(--status-unsolved)'}
				></span>
				<span class="h-1 rounded-full bg-border" style:width="{[60, 44, 52, 36][i]}%"></span>
			</div>
		{/each}
	</div>
</div>
