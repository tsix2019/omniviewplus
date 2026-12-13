const { defineConfig } = require('eslint/config');
const expoConfig = require('eslint-config-expo/flat');

// The no-hardcoded-copy guard (p4-02 preflight B9, review I2).
// react/jsx-no-literals (noStrings) rejects text written directly as a JSX
// child, including {'…'} and template literals. With ignoreProps (required by
// the plan) it skips every prop and every literal nested inside a ternary or a
// logical expression, so the no-restricted-syntax selectors below cover those
// routes. A literal counts as text when it contains a letter (Latin, Cyrillic,
// kana, CJK or Hangul); glyphs such as '\u2713' and punctuation stay allowed.
const LETTER = String.raw`/[A-Za-z\u00C0-\u024F\u0400-\u04FF\u3040-\u30FF\u3400-\u9FFF\uAC00-\uD7AF]/`;
const TEXT = `:matches(Literal[value=${LETTER}], TemplateLiteral:has(> TemplateElement[value.raw=${LETTER}]))`;
// A text literal as a ternary branch or as the right side of && / || / ??.
const BRANCH = `:matches(${TEXT}.consequent, ${TEXT}.alternate, ${TEXT}.right)`;
const COND = ':matches(ConditionalExpression, LogicalExpression)';
// Props whose string value is shown or read out to the user.
const TEXT_PROPS =
  'JSXAttribute[name.name=/^(accessibilityLabel|accessibilityHint|aria-label|title|subtitle|placeholder|label|helper|message|actionLabel|value|caption|headerTitle|tabBarLabel|alt)$/]';
// Screen options such as <Stack.Screen options={{ title: … }} />.
const OPTION_TEXT =
  'JSXAttribute[name.name="options"] > JSXExpressionContainer > ObjectExpression > Property[key.name=/^(title|headerTitle|headerBackTitle|tabBarLabel|tabBarAccessibilityLabel)$/]';
const CHILD = 'JSXExpressionContainer:matches(JSXElement > *, JSXFragment > *)';
const MESSAGE = 'User-visible text must come from the language packs (t(…)).';

const textSelectors = [
  `${CHILD} > ${COND} > ${BRANCH}`,
  `${CHILD} > ${COND} > ${COND} > ${BRANCH}`,
  `${TEXT_PROPS} > ${TEXT}`,
  `${TEXT_PROPS} > JSXExpressionContainer > ${TEXT}`,
  `${TEXT_PROPS} > JSXExpressionContainer > ${COND} > ${BRANCH}`,
  `${TEXT_PROPS} > JSXExpressionContainer > ${COND} > ${COND} > ${BRANCH}`,
  `${OPTION_TEXT} > ${TEXT}.value`,
  `${OPTION_TEXT} > ${COND} > ${BRANCH}`,
].map((selector) => ({ selector, message: MESSAGE }));

module.exports = defineConfig([
  expoConfig,
  {
    ignores: ['node_modules/*', 'android/*', 'ios/*', '.expo/*', 'dist/*', 'coverage/*', 'src/api/schema.d.ts'],
  },
  {
    // User-visible text must come from the language packs; see the comment on
    // LETTER above for what each rule covers.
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
      'no-restricted-syntax': ['error', ...textSelectors],
    },
  },
  {
    files: ['jest.setup.ts', '**/__tests__/**'],
    rules: {
      '@typescript-eslint/no-require-imports': 'off',
    },
  },
]);
