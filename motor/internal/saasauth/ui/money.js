'use strict';
// Match the API's explicit minor-unit contract, independent of CLDR's
// display convention for COP (some runtimes default to zero decimals).
function currencyDigits(code){const known={COP:2,USD:2,EUR:2,MXN:2,JPY:0,KWD:3};return Object.hasOwn(known,code)?known[code]:new Intl.NumberFormat('es-CO',{style:'currency',currency:code}).resolvedOptions().maximumFractionDigits}
function moneyToMinor(raw,code){
  const digits=currencyDigits(code),m=raw.trim().match(/^(\d+)(?:[.,](\d+))?$/);
  if(!m||(m[2]||'').length>digits||m[1].length>13)throw new Error('Escribe un precio válido sin separadores de miles.');
  const n=BigInt(m[1])*10n**BigInt(digits)+BigInt((m[2]||'').padEnd(digits,'0')||'0');
  if(n>1000000000000n)throw new Error('El precio supera el máximo permitido.');
  return Number(n);
}
function moneyFromMinor(n,code){const digits=currencyDigits(code);return (n/10**digits).toFixed(digits)}
function moneyLabel(n,code){const digits=currencyDigits(code);return new Intl.NumberFormat('es-CO',{style:'currency',currency:code,currencyDisplay:'code',minimumFractionDigits:0,maximumFractionDigits:digits}).format(n/10**digits)}

if(typeof module !== 'undefined' && module.exports) module.exports={currencyDigits,moneyToMinor,moneyFromMinor,moneyLabel};
