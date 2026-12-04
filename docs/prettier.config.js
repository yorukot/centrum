/** @type {import("prettier").Config} */
const config = {
	// The same style as frontend/, with the indentation that /.editorconfig sets:
	// tabs in .ts and .js, two spaces in .astro and .css.
	singleQuote: true,
	trailingComma: 'none',
	printWidth: 100,
	plugins: ['prettier-plugin-astro', 'prettier-plugin-tailwindcss'],
	overrides: [{ files: '*.astro', options: { parser: 'astro' } }],
	tailwindStylesheet: './src/styles/docs.css'
};

export default config;
