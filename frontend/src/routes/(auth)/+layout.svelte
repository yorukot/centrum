<script lang="ts">
	let { children } = $props();
</script>

<div class="relative flex min-h-dvh flex-col items-center bg-bg px-6">
	<div class="flex w-full max-w-[340px] flex-1 flex-col justify-center py-16">
		{@render children()}
	</div>
	<footer class="pb-6 text-2xs text-faint">
		Centrum coordinates collaboration, not execution.
	</footer>
</div>
