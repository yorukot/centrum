import { createSubscriber } from 'svelte/reactivity';

/**
 * A shared, lazily running clock for relative timestamps. Reading `clock.now`
 * inside an effect/template subscribes; one interval serves every subscriber and
 * stops when nobody is listening.
 */
class Clock {
	#now = Date.now();
	#subscribe = createSubscriber((update) => {
		this.#now = Date.now();
		const id = setInterval(() => {
			this.#now = Date.now();
			update();
		}, 15_000);
		return () => clearInterval(id);
	});

	get now(): number {
		this.#subscribe();
		return this.#now;
	}
}

export const clock = new Clock();
