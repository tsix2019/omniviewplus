const { defineConfig } = require('eslint/config');
const expoConfig = require('eslint-config-expo/flat');

module.exports = defineConfig([
  expoConfig,
  {
    ignores: ['node_modules/*', 'android/*', 'ios/*', '.expo/*', 'dist/*', 'coverage/*', 'src/api/schema.d.ts'],
  },
  {
    // User-visible text must come from the language packs. noStrings also
    // catches literals wrapped in JSX expressions such as {'Retry'}; only icon
    // glyphs and punctuation may appear as literals.
    files: ['app/**/*.tsx', 'src/**/*.tsx'],
    ignores: ['**/__tests__/**', 'src/test/**'],
    rules: {
      'react/jsx-no-literals': [
        'error',
        {
          noStrings: true,
          ignoreProps: true,
          allowedStrings: [
            '\u26A0\uFE0E', // warning sign, text style
            '\u2139\uFE0E', // information source, text style
            '\u203C\uFE0E', // double exclamation, text style
            '\u203A', // single right-pointing angle quote
            '\u2713', // check mark
            '\u2715', // multiplication x
            '\u00B7', // middle dot
            '\u2022', // bullet
            '\u2014', // em dash
            ':',
            '/',
            '-',
            '%',
            '(',
            ')',
          ],
        },
      ],
    },
  },
  {
    files: ['jest.setup.ts', '**/__tests__/**'],
    rules: {
      '@typescript-eslint/no-require-imports': 'off',
    },
  },
]);
