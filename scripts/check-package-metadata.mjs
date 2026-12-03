import { readFileSync } from 'node:fs';

const read = (path) => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8');
const packageJSON = JSON.parse(read('frontend/package.json'));
const buildConfig = read('build/config.yml');
const appService = read('internal/appservice/service.go');
const mainGo = read('main.go');

function configValue(key) {
  const match = buildConfig.match(new RegExp(`^  ${key}:\\s*["']?([^"'#\\r\\n]+)["']?\\s*(?:#.*)?$`, 'm'));
  if (!match) throw new Error(`Missing build/config.yml info.${key}`);
  return match[1].trim();
}

const expected = {
  version: configValue('version'),
  productName: configValue('productName'),
};

const serviceVersion = appService.match(/ApplicationVersion\s*=\s*"([^"]+)"/)?.[1];
const serviceName = appService.match(/ApplicationName\s*=\s*"([^"]+)"/)?.[1];
const runtimeName = mainGo.match(/Name:\s*"([^"]+)"/)?.[1];

const errors = [];
if (packageJSON.version !== expected.version) {
  errors.push(`frontend/package.json version (${packageJSON.version}) does not match build/config.yml (${expected.version})`);
}
if (serviceVersion !== expected.version) {
  errors.push(`ApplicationVersion (${serviceVersion ?? 'missing'}) does not match build/config.yml (${expected.version})`);
}
if (serviceName !== expected.productName) {
  errors.push(`ApplicationName (${serviceName ?? 'missing'}) does not match build/config.yml (${expected.productName})`);
}
if (runtimeName !== expected.productName) {
  errors.push(`Wails application name (${runtimeName ?? 'missing'}) does not match build/config.yml (${expected.productName})`);
}

if (errors.length) {
  console.error('Agent Hub package metadata is inconsistent:');
  for (const error of errors) console.error(`- ${error}`);
  process.exitCode = 1;
} else {
  console.log(`Package metadata is consistent: ${expected.productName} ${expected.version}`);
}
