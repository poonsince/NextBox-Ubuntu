// Run with Playwright available (NODE_PATH may point to a shared installation).
// The only backend is the in-page fixture; this cannot touch desktop networking.
import { createRequire } from 'node:module'
import { fileURLToPath } from 'node:url'
import { mkdir } from 'node:fs/promises'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'
import vue from '@vitejs/plugin-vue'
const { chromium } = createRequire(import.meta.url)('playwright')
const root = fileURLToPath(new URL('../', import.meta.url))

test('title-bar quit requires confirmation, supports cancellation and retries, and is always visible', async () => {
 let server
 const fixturePlugin = { name: 'exit-fixture', configureServer(s) {
 s.middlewares.use('/__exit_test', async (_req,res,next) => {
  try {
   res.setHeader('Content-Type','text/html')
   res.end(await server.transformIndexHtml('/__exit_test', `<!doctype html><html lang="zh-CN"><head><link rel="icon" href="data:,"></head><body><div id="app"></div><script type="module">
    window.exitFixture = { calls:[], fail:false, pending:false, release:null };
    window.go = {app:{App:{Quit:async()=>{const f=window.exitFixture;f.calls.push('quit');if(f.fail)throw Error('Fixture: quit failed');if(f.pending)await new Promise(r=>f.release=r)},CloseWindow:async()=>window.exitFixture.calls.push('close')}}};
    window.runtime = {WindowIsMaximised:async()=>false,WindowMinimise:()=>window.exitFixture.calls.push('minimise'),WindowToggleMaximise:()=>window.exitFixture.calls.push('maximise')};
    const [{createApp,h},{default:TitleBar},{default:DialogHost},{default:Toasts},{default:LockScreen},{state},{dialog},{setLang}] = await Promise.all([import('vue'),import('/src/components/TitleBar.vue'),import('/src/components/DialogHost.vue'),import('/src/components/Toasts.vue'),import('/src/components/LockScreen.vue'),import('/src/state.ts'),import('/src/util.ts'),import('/src/i18n/index.ts')]);
    window.testState=state;window.testDialog=dialog;window.testSetLang=setLang;
    document.documentElement.style.setProperty('--accent','#1677ff');
    state.app={platform:{os:'linux',trayAvailable:true},running:true,proxyMode:'tun'};
    createApp({render:()=>[h(TitleBar),h('main',{style:'padding:32px;color:var(--text-2)'},'NextBox · 退出确认验收'),h(DialogHost),h(Toasts),state.app.locked?h(LockScreen):null]}).mount('#app');
    import('/src/style.css');
   </script></body></html>`))
  } catch(err){ next(err) }
 })
 }}
 server = await createServer({ root, configFile:false, plugins:[vue(),fixturePlugin], optimizeDeps:{include:['vue'],noDiscovery:true}, server:{host:'127.0.0.1',port:0,hmr:false} })
 await server.listen()
 const browser = await chromium.launch({executablePath:process.env.CHROME_BIN || '/usr/bin/google-chrome',headless:true,args:['--no-sandbox']})
 try {
  const page = await browser.newPage({viewport:{width:1080,height:680}})
  page.on('pageerror',error=>console.error(error.message))
  page.on('console',msg=>{if(msg.type()==='error')console.error(msg.text())})
  await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/__exit_test`)
  await page.locator('.titlebar').waitFor()
  const quit = page.getByRole('button',{name:'退出 NextBox',exact:true})
  assert.equal(await quit.count(),1,'quit button must remain available with a working tray')
  assert.equal(await quit.evaluate(el=>el.nextElementSibling.title),'最小化')
  await page.evaluate(()=>{window.testState.app.locked=true;window.testState.app.encryption='password';window.testState.app.platform.trayAvailable=false})
  await quit.click()
  await page.locator('.modal').waitFor()
  const accessible = await page.locator('.modal-foot button').last().evaluate(el=>{const b=el.getBoundingClientRect();return el.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2))})
  assert.equal(accessible,true,'quit confirmation must remain accessible above the lock screen')
  assert.match(await page.locator('.modal').innerText(),/断开.*代理/)
  assert.match(await page.locator('.modal').innerText(),/TUN/)
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),[])
  await page.getByRole('button',{name:'取消',exact:true}).click()
  await page.evaluate(()=>{window.testState.app.locked=false;window.testState.app.platform.trayAvailable=true})
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),[])
  await quit.click()
  await page.keyboard.press('Escape')
  await page.locator('.modal').waitFor({state:'hidden'})
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),[])
  await quit.click()
  await page.locator('.mask').click({position:{x:10,y:10}})
  await page.locator('.modal').waitFor({state:'hidden'})
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),[])
  await quit.click()
  await quit.evaluate(el=>el.click())
  assert.equal(await page.locator('.modal').count(),1)
  if(process.env.NEXTBOX_UI_EVIDENCE){await mkdir(process.env.NEXTBOX_UI_EVIDENCE,{recursive:true});await page.waitForFunction(()=>{const m=document.querySelector('.mask');return m && getComputedStyle(m).opacity==='1' && !m.className.includes('modal-enter')});await page.screenshot({path:process.env.NEXTBOX_UI_EVIDENCE+'/exit-confirm-light.png',animations:'disabled'})}
  await page.evaluate(()=>window.exitFixture.fail=true)
  await page.getByRole('button',{name:'确认退出',exact:true}).click()
  await page.getByText('Fixture: quit failed',{exact:true}).waitFor()
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),['quit'])
  await page.evaluate(()=>{window.exitFixture.fail=false;window.exitFixture.pending=true;document.documentElement.classList.add('dark')})
  await quit.click()
  if(process.env.NEXTBOX_UI_EVIDENCE){await page.waitForFunction(()=>{const m=document.querySelector('.mask');return m && getComputedStyle(m).opacity==='1' && !m.className.includes('modal-enter')});await page.screenshot({path:process.env.NEXTBOX_UI_EVIDENCE+'/exit-confirm-dark.png',animations:'disabled'})}
  await page.getByRole('button',{name:'确认退出',exact:true}).click()
  assert.equal(await quit.isDisabled(),true,'pending exit must not be submitted twice')
  await page.evaluate(()=>window.exitFixture.release())
  await page.waitForFunction(()=>!document.querySelector('.win button').disabled)
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),['quit','quit'])
  for(const tray of [false,true]){await page.evaluate(v=>window.testState.app.platform.trayAvailable=v,tray);assert.equal(await quit.isVisible(),true)}
  await page.getByTitle('最小化',{exact:true}).click()
  await page.getByTitle('最大化',{exact:true}).click()
  await page.getByTitle('关闭',{exact:true}).click()
  assert.deepEqual(await page.evaluate(()=>window.exitFixture.calls),['quit','quit','minimise','maximise','close'])
  for(const [lang,title,confirm] of [['en','Quit NextBox','Quit'],['zh-TW','結束 NextBox','確認結束']]){
   await page.evaluate(l=>window.testSetLang(l),lang)
   await page.locator('.win button').first().click()
   // Existing title-bar translations refresh when the app remounts; dialog text is resolved on click.
   assert.equal(await page.locator('.modal-title').innerText(),title)
   assert.equal(await page.getByRole('button',{name:confirm,exact:true}).count(),1)
   await page.keyboard.press('Escape')
   await page.locator('.modal').waitFor({state:'hidden'})
  }
 } finally {await browser.close();await server.close()}
})
