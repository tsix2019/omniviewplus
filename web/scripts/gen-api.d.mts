export declare const SPEC: string
export declare const OUTPUT: string
export declare function generate(): Promise<string>
export declare function parseArgs(argv: string[]): { check: boolean; out: string }
