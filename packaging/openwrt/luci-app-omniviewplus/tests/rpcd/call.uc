// Loads the rpcd plugin the way rpcd does (the file's return value) and
// prints the reply of one method as JSON.
// Usage: ucode call.uc PLUGIN METHOD

'use strict';

const plugin = loadfile(ARGV[0])();
const reply = plugin['luci.omniviewplus'][ARGV[1]].call({ args: {} });

printf('%J\n', reply);
