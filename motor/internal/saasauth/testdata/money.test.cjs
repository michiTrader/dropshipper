const test=require('node:test'),assert=require('node:assert/strict');
const {moneyToMinor,moneyFromMinor,moneyLabel}=require('../ui/money.js');
test('money is stored in minor units without floating input rounding',()=>{
  assert.equal(moneyToMinor('69000','COP'),6900000);
  assert.equal(moneyToMinor('50,25','USD'),5025);
  assert.equal(moneyToMinor('0.01','USD'),1);
  assert.equal(moneyToMinor('0','COP'),0);
  assert.equal(moneyToMinor('1000','JPY'),1000);
  assert.equal(moneyToMinor('1,005','KWD'),1005);
  assert.equal(moneyFromMinor(6900000,'COP'),'69000.00');
  assert.match(moneyLabel(6900000,'COP'),/69[.,]000/);
  for(const s of ['','-5','69.000','1,000.99','1e4','NaN','1.234','9999999999999999']){
    assert.throws(()=>moneyToMinor(s,'COP'),Error,s);
  }
});
