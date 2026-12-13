import vm from 'node:vm';

// Runs an expo-widgets layout the way the widget runtime does.
//
// babel-preset-expo turns every function that starts with the 'widget'
// directive into its source text; the widget extension later evaluates that
// text with the Expo UI components and modifiers as globals (expo-widgets
// bundle/index.ts). Here the text is evaluated in an empty context that holds
// only those globals, so a layout that reads anything else (a constant from
// its module, an import that is not an Expo UI export) throws a ReferenceError
// as it would on the phone. Components become their names and modifiers
// become { name, args } records, so tests can read the tree.

export interface LayoutElement {
  type: string;
  key: string | null;
  props: Record<string, unknown>;
}

export interface ModifierCall {
  name: string;
  args: unknown[];
}

export type LayoutFunction = (props: object, environment: object) => unknown;

const GLOBALS = {
  ios: {
    components: ['VStack', 'HStack', 'ZStack', 'Spacer', 'Text', 'Image'],
    modifiers: [
      'containerBackground',
      'font',
      'foregroundStyle',
      'lineLimit',
      'minimumScaleFactor',
      'monospacedDigit',
      'padding',
    ],
  },
  android: {
    components: ['Box', 'Column', 'Row', 'Spacer', 'Text'],
    modifiers: ['background', 'fillMaxSize', 'fillMaxWidth', 'padding', 'paddingAll', 'width'],
  },
} as const;

function element(type: unknown, config: Record<string, unknown> | null, maybeKey?: unknown): LayoutElement {
  const { key = maybeKey, ...props } = config ?? {};
  return { type: String(type), key: key === undefined || key === null ? null : String(key), props };
}

/** The layout a createWidget / createLiveActivity call received, as a callable function. */
export function loadLayout(source: unknown, platform: 'ios' | 'android'): LayoutFunction {
  if (typeof source !== 'string') {
    throw new Error("Expected the layout's source text: the 'widget' directive must be the function's first statement.");
  }
  const context: Record<string, unknown> = {
    _jsx: element,
    _jsxs: element,
    _Fragment: 'Fragment',
  };
  for (const name of GLOBALS[platform].components) context[name] = name;
  for (const name of GLOBALS[platform].modifiers) context[name] = (...args: unknown[]): ModifierCall => ({ name, args });
  // react-native's PlatformColor, as the widget runtime's stub returns it.
  if (platform === 'ios') context.PlatformColor = (...names: string[]) => ({ semantic: names });
  vm.createContext(context);
  return vm.runInContext(`(${source})`, context) as LayoutFunction;
}

function isElement(node: unknown): node is LayoutElement {
  return typeof node === 'object' && node !== null && typeof (node as LayoutElement).type === 'string' && 'props' in node;
}

/** The element children of a node, flattened; null, false and strings are dropped as the native renderers do. */
export function childElements(node: LayoutElement): LayoutElement[] {
  const out: LayoutElement[] = [];
  const add = (child: unknown) => {
    if (Array.isArray(child)) child.forEach(add);
    else if (isElement(child)) out.push(child);
  };
  add(node.props.children);
  return out;
}

/** Every element of the tree in document order, the node itself first. */
export function allElements(node: unknown): LayoutElement[] {
  if (!isElement(node)) return [];
  return [node, ...childElements(node).flatMap(allElements)];
}

export function findAll(node: unknown, type: string): LayoutElement[] {
  return allElements(node).filter((e) => e.type === type);
}

/** The text a Text element shows (its string and number children). */
export function textOf(node: LayoutElement): string {
  const parts: string[] = [];
  const add = (child: unknown) => {
    if (Array.isArray(child)) child.forEach(add);
    else if (typeof child === 'string' || typeof child === 'number') parts.push(String(child));
  };
  add(node.props.children);
  return parts.join('');
}

/** The texts of all Text elements in document order. */
export function texts(node: unknown): string[] {
  return findAll(node, 'Text').map(textOf);
}

/** The Text element that shows exactly this text. */
export function textElement(node: unknown, text: string): LayoutElement {
  const found = findAll(node, 'Text').find((e) => textOf(e) === text);
  if (!found) throw new Error(`No Text shows ${JSON.stringify(text)}; texts: ${JSON.stringify(texts(node))}`);
  return found;
}

export function modifiers(node: LayoutElement): ModifierCall[] {
  const list = node.props.modifiers;
  return Array.isArray(list) ? (list as ModifierCall[]) : [];
}

export function modifier(node: LayoutElement, name: string): ModifierCall | undefined {
  return modifiers(node).find((m) => m.name === name);
}
