// Lucide, the web app's icon set, from lucide-static: each icon's shapes,
// keyed by its name in kebab-case.
import iconNodes from 'lucide-static/icon-nodes.json';

/** A Lucide icon's name, in kebab-case: "book-open". */
export type IconName = keyof typeof iconNodes;

/** Every Lucide icon's name, which a page's `icon` must be one of. */
export const iconNames = Object.keys(iconNodes) as [IconName, ...IconName[]];

// Each shape is an element's name and its attributes.
const shapes = iconNodes as Record<IconName, [string, Record<string, string>][]>;

/** The shapes of a Lucide icon as SVG markup, for a 24 by 24 viewBox. */
export function iconShapes(name: IconName): string {
	return shapes[name]
		.map(([tag, attributes]) => {
			const list = Object.entries(attributes).map(([key, value]) => ` ${key}="${value}"`);
			return `<${tag}${list.join('')}/>`;
		})
		.join('');
}
