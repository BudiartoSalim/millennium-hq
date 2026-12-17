// Runs tsc from the engine's copy of a release, as
// `node -e <guard and this> -- <compiler> <arguments>`. process.argv is then
// what tsc reads when it is started as a file: node, itself, the arguments.
const compiler = process.argv[1];
allowModule(compiler);
require(compiler);
