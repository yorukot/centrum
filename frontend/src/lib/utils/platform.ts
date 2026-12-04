/** True on macOS / iOS, where `mod` means ⌘ instead of Ctrl. */
export const isMac: boolean =
	typeof navigator !== 'undefined' &&
	/mac|iphone|ipad|ipod/i.test(
		(navigator as Navigator & { userAgentData?: { platform?: string } }).userAgentData?.platform ??
			navigator.platform ??
			navigator.userAgent
	);
