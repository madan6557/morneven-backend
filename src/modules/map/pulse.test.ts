import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import {publicSurvey} from './pulse.js';

test('atlas allows survey fields and ignores author-only changes',()=>{
  const event={date:'16 Halwen',message:'Ferry arrived',kind:'crossing_open',target:'lira',metrics:{private:1}};
  const raw={world_id:'gemora-yar',tick:23591,anchor_ms:1,server_ms:2,calendar:[],routes:[],
    regions:[{id:'lira',weather:'Rain',temp_c:22,population:800,food_security:1,sentiment:80,clearance:7}],
    proposals:['draft'],events:[event,{...event,kind:'diplomacy_change'},{...event,message:'[L6] embargo'}]};
  const out=publicSurvey(raw);
  assert.equal(out.events.length,1);
  assert.equal('proposals' in out,false);
  assert.equal('metrics' in out.events[0],false);
  assert.equal('clearance' in out.regions[0],false);
  assert.throws(()=>publicSurvey({...raw,world_id:'test'}));
});

const file=process.env.GEMORA_TEST_SURVEY;
test('accepts a real /v1/atlas payload',{skip:!file},()=>{
  const view=publicSurvey(JSON.parse(readFileSync(file!,'utf8')));
  assert.equal(view.regions.length,26);
  assert.equal(view.routes.length,42);
  assert.equal(view.calendar.find(o=>o.id==='review')?.interval,10);
  assert.equal(view.calendar.find(o=>o.id==='light')?.day,296);
  assert.ok(view.regions.some(r=>r.id==='lira'));
  assert.equal(view.markets?.length,208);
  assert.equal(view.factions?.length,5);
  assert.ok(view.factions?.some(f=>f.id===view.regions[0].faction_id));
  assert.equal(view.currency?.code,'KRM');
  assert.equal(view.currency?.reference_fiat,'IDR');
  assert.equal(view.currency?.base_idr_per_krm,1200);
  assert.ok((view.currency?.idr_per_krm ?? 0) >= 100);
});
