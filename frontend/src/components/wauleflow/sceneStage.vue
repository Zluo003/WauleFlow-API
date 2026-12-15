<template>
  <div ref="host" class="sceneStage" :class="{ sceneLight: light, sceneMinimal: minimal }">
    <canvas ref="canvas" aria-label="可交互的三维白模预演：拖动画面环绕，点击镜头切换机位" @pointerdown="startDrag" @pointermove="drag" @pointerup="stopDrag" @pointercancel="stopDrag" />
    <img v-if="failed" class="sceneFallback" src="/wauleflow/templeFrame.webp" alt="WauleDirector古城白模场景" />
    <div class="sceneVignette"></div><div class="sceneCoordinates">WAULEDIRECTOR / SCENE 001<br /><span>31° 13′ N — IMAGINATION</span></div>
    <div class="sceneBadge"><i></i> {{ wireframe ? 'WIREFRAME' : 'LIVE PREVIS' }}</div>
    <div class="sceneCallout calloutActor"><span></span><i>人物走位</i><b>ACTOR_01</b></div><div class="sceneCallout calloutCam"><span></span><i>机位 {{ shot + 1 }}</i><b>{{ ['35MM / ESTABLISHING','50MM / DOLLY','85MM / CLOSE-UP'][shot] }}</b></div>
    <div class="sceneToolbox" v-if="!minimal"><button :class="{ active: !wireframe }" aria-label="切换白模与线框" @click="wireframe = !wireframe"><flowIcon :name="wireframe ? 'layers' : 'cube'" :size="16" /><span>{{ wireframe ? '线框' : '白模' }}</span></button><button :class="{ active: playing }" aria-label="播放或暂停三维预演" @click="playing = !playing"><flowIcon :name="playing ? 'pause' : 'play'" :size="14" /></button></div>
    <div class="sceneShots"><button v-for="(label,index) in ['全景','推进','特写']" :key="label" :class="{ active: shot === index }" @click="shot = index"><span>0{{ index + 1 }}</span>{{ label }}</button><span class="dragHint">拖动以环绕场景 <flowIcon name="upRight" :size="12" /></span></div>
  </div>
</template>
<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, watch } from 'vue'
import * as THREE from 'three'
import flowIcon from './flowIcon.vue'
const props = withDefaults(defineProps<{ light?: boolean; minimal?: boolean; cameraShot?: number }>(), { light: false, minimal: false })
const host = ref<HTMLDivElement>()
const canvas = ref<HTMLCanvasElement>()
const failed = ref(false)
const wireframe = ref(false)
const playing = ref(true)
const shot = ref(props.cameraShot ?? 0)
watch(() => props.cameraShot, value => { if(value !== undefined)shot.value=value })
let cleanup = () => {}
let dragState: { x: number; angle: number } | null = null
let orbitOffset = 0
let userAngle = 0
function startDrag(event: PointerEvent) { dragState = { x: event.clientX, angle: userAngle }; canvas.value?.setPointerCapture(event.pointerId) }
function drag(event: PointerEvent) { if (dragState) userAngle = dragState.angle + (event.clientX - dragState.x) * .006 }
function stopDrag() { dragState = null }
onMounted(() => {
 if (!canvas.value || !host.value) return
 let renderer: THREE.WebGLRenderer
 try { renderer = new THREE.WebGLRenderer({ canvas: canvas.value, antialias: true, alpha: true, powerPreference: 'low-power' }) } catch { failed.value = true; return }
 renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.6)); renderer.shadowMap.enabled = true; renderer.shadowMap.type = THREE.PCFSoftShadowMap; renderer.toneMapping = THREE.ACESFilmicToneMapping; renderer.toneMappingExposure = props.light ? 1.4 : 1.15
 const scene = new THREE.Scene(); scene.fog = new THREE.FogExp2(props.light ? '#e7e9e9' : '#0c111c', .024)
 const camera = new THREE.PerspectiveCamera(36, 1, .1, 150)
 scene.add(new THREE.AmbientLight('#a6bad7', props.light ? 2 : 1.4))
 const sun = new THREE.DirectionalLight('#f0eadc', 4); sun.position.set(-5, 12, 8); sun.castShadow = true; sun.shadow.mapSize.set(1024, 1024); Object.assign(sun.shadow.camera, { left: -14, right: 14, top: 14, bottom: -14 }); sun.shadow.bias = -.001; scene.add(sun)
 const blueLight = new THREE.PointLight('#4d87ff', 90, 20); blueLight.position.set(1, 3, 0); scene.add(blueLight)
 const materials: THREE.MeshStandardMaterial[] = []
 function mat(color: string, roughness = .8) { const m = new THREE.MeshStandardMaterial({ color, roughness, metalness: .12 }); materials.push(m); return m }
 const stone = mat('#c8cbd0'); const darkStone = mat('#6e7788'); const floorMat = mat('#202938'); const blue = mat('#517aff', .38); const actorMat = mat('#f1ece1'); const trimMat = mat('#dbe2ea'); const blackMat = mat('#121824')
 function box(w: number, h: number, d: number, x: number, y: number, z: number, material = stone) { const m = new THREE.Mesh(new THREE.BoxGeometry(w,h,d),material); m.position.set(x,y,z); m.castShadow = true; m.receiveShadow = true; scene.add(m); return m }
 box(18,.45,13,0,-.55,0,floorMat); box(17.6,.12,12.6,0,-.26,0,darkStone); box(16.8,.12,11.8,0,-.15,0,floorMat)
 const grid = new THREE.GridHelper(17,34, '#344054', '#2a3545'); grid.position.y=-.07; scene.add(grid)
 // A miniature film set: stepped podium, colonnades and an open architectural frame.
 for(let j=0;j<4;j++) box(5.2,.17,3.8+j*.42,-1,j*.17,-2+j*.21,darkStone)
 box(5.6,.25,3.8,-1,.71,-2,stone)
 for(const x of [-3.35,1.35]) for(const z of [-3.4,-.6]) { box(.5,3.7,.5,x,2.65,z); box(.75,.16,.75,x,.92,z,trimMat); box(.75,.18,.75,x,4.52,z,trimMat) }
 box(5.6,.4,3.8,-1,4.8,-2,stone); box(5.95,.16,4.05,-1,5.08,-2,trimMat); box(4.4,.15,3.2,-1,5.24,-2,darkStone)
 // Back wall and a large blue light portal.
 box(5.4,2.6,.3,-1,2.1,-3.6,darkStone); box(2.2,2.5,.34,-1,2.02,-3.4,blackMat)
 const portal = new THREE.Mesh(new THREE.TorusGeometry(1.05,.045,12,70),blue); portal.position.set(-1,2.23,-3.17); scene.add(portal)
 const disk = new THREE.Mesh(new THREE.CircleGeometry(.96,64),new THREE.MeshBasicMaterial({color:'#244dcb',transparent:true,opacity:.2}));disk.position.copy(portal.position);disk.position.z+=.02;scene.add(disk)
 // Side architecture and geometric landscape.
 for(const x of [-6.4,6.4]) { box(1.65,2.8,5,x,1.32,-1,darkStone);box(1.9,.2,5.3,x,2.85,-1,trimMat); for(let j=0;j<4;j++)box(.1,2.85,.13,x+(x<0?.85:-.85),1.35,-3+j*1.3,stone) }
 for(const [x,z,r] of [[-5,3.7,.9],[6,3,.75],[-5.7,-4.5,.9],[5,-4.3,.7]]) {
  const trunk=new THREE.Mesh(new THREE.CylinderGeometry(.07,.1,.9,6),darkStone);trunk.position.set(x,.35,z);scene.add(trunk)
  const crown=new THREE.Mesh(new THREE.IcosahedronGeometry(r,0),stone);crown.position.set(x,1.3,z);crown.castShadow=true;scene.add(crown)
 }
 const actors: THREE.Group[]=[]
 for(let i=0;i<3;i++){ const g=new THREE.Group();const m=i===0?blue:actorMat;const body=new THREE.Mesh(new THREE.CapsuleGeometry(.16,.42,4,8),m);body.position.y=.66;body.castShadow=true;g.add(body);const head=new THREE.Mesh(new THREE.SphereGeometry(.14,12,8),m);head.position.y=1.13;g.add(head);for(const x of [-.08,.08]){const leg=new THREE.Mesh(new THREE.CylinderGeometry(.05,.055,.37,6),m);leg.position.set(x,.2,0);g.add(leg)}g.position.set(-1+i*1.6,0,1.2+i*.65);actors.push(g);scene.add(g) }
 const curve=new THREE.CatmullRomCurve3([new THREE.Vector3(-3,.02,3.3),new THREE.Vector3(-1,.02,2.4),new THREE.Vector3(1,.02,2),new THREE.Vector3(3,.02,1.1)])
 const lineGeo=new THREE.BufferGeometry().setFromPoints(curve.getPoints(90));const pathLine=new THREE.Line(lineGeo,new THREE.LineDashedMaterial({color:'#7193ff',dashSize:.16,gapSize:.11,transparent:true,opacity:.8}));pathLine.computeLineDistances();scene.add(pathLine)
 const cameraModel=new THREE.Group(); const cameraBody=new THREE.Mesh(new THREE.BoxGeometry(.4,.28,.5),blue);cameraBody.position.y=1.2;cameraModel.add(cameraBody);for(const x of [-.2,.2]){const reel=new THREE.Mesh(new THREE.CylinderGeometry(.12,.12,.08,16),darkStone);reel.rotation.x=Math.PI/2;reel.position.set(x,1.44,0);cameraModel.add(reel)}const tripod=new THREE.Mesh(new THREE.ConeGeometry(.26,1.05,3,1,true),darkStone);tripod.position.y=.55;cameraModel.add(tripod);cameraModel.position.set(4,0,4);scene.add(cameraModel)
 const frustumPoints=[new THREE.Vector3(4,1.2,4),new THREE.Vector3(-2,3,-2),new THREE.Vector3(1,3,-2),new THREE.Vector3(4,1.2,4),new THREE.Vector3(1,.4,-2),new THREE.Vector3(-2,.4,-2),new THREE.Vector3(4,1.2,4)]
 const frustumGeo=new THREE.BufferGeometry().setFromPoints(frustumPoints);scene.add(new THREE.Line(frustumGeo,new THREE.LineBasicMaterial({color:'#627deb',transparent:true,opacity:.35})))
 const resize = new ResizeObserver(() => { if (!host.value) return;const {width,height}=host.value.getBoundingClientRect();renderer.setSize(width,height,false);camera.aspect=width/height;camera.updateProjectionMatrix() });resize.observe(host.value)
 const media=window.matchMedia('(prefers-reduced-motion: reduce)');let visible=true;const visibility=new IntersectionObserver(([entry])=>{visible=entry.isIntersecting},{rootMargin:'100px'});visibility.observe(host.value)
 const positions=[new THREE.Vector3(16,12,19),new THREE.Vector3(10,5.4,11),new THREE.Vector3(3.2,3.2,7.1)];const targets=[new THREE.Vector3(0,1.2,0),new THREE.Vector3(-.5,1.4,-1),new THREE.Vector3(-1,1.8,-1.7)];const look=new THREE.Vector3(0,1.2,0);camera.position.copy(positions[0]);let frame=0;let previous=performance.now();let elapsed=0
 const stopWatch=watch(wireframe,(value)=>materials.forEach(m=>{m.wireframe=value}))
 function render(now:number){frame=requestAnimationFrame(render);const delta=Math.min((now-previous)/1000,.05);previous=now;if(!visible||document.hidden)return;if(playing.value&&!media.matches){elapsed+=delta;orbitOffset=Math.sin(elapsed*.15)*.1;actors[0].position.x=-1+Math.sin(elapsed*.5)*1.25;actors[0].position.z=1.8+Math.cos(elapsed*.5)*.4;portal.rotation.z=elapsed*.15}const desired=positions[shot.value].clone();const angle=userAngle+orbitOffset;const x=desired.x;desired.x=x*Math.cos(angle)+desired.z*Math.sin(angle);desired.z=desired.z*Math.cos(angle)-x*Math.sin(angle);camera.position.lerp(desired,media.matches?1:.035);look.lerp(targets[shot.value],media.matches?1:.05);camera.lookAt(look);renderer.render(scene,camera)}
 frame=requestAnimationFrame(render)
 cleanup=()=>{cancelAnimationFrame(frame);resize.disconnect();visibility.disconnect();stopWatch();scene.traverse(o=>{if(o instanceof THREE.Mesh||o instanceof THREE.Line){o.geometry.dispose();const ms=Array.isArray(o.material)?o.material:[o.material];ms.forEach(m=>m.dispose())}});renderer.dispose()}
})
onBeforeUnmount(()=>cleanup())
</script>

<style scoped>
.sceneStage{position:relative;height:100%;min-height:330px;overflow:hidden;border:1px solid var(--line);background:#101925}.sceneStage canvas{display:block;width:100%;height:100%;touch-action:none;cursor:grab}.sceneStage canvas:active{cursor:grabbing}.sceneFallback{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}.sceneVignette{position:absolute;inset:0;background:linear-gradient(180deg,rgba(4,8,15,.33),transparent 38%,rgba(3,7,12,.62));pointer-events:none}.sceneCoordinates{position:absolute;top:18px;left:19px;color:#dbe6f2;font:9px/1.5 'DM Mono',monospace;letter-spacing:.08em}.sceneCoordinates span{color:#8e9cac}.sceneBadge{position:absolute;top:17px;right:18px;display:flex;align-items:center;gap:7px;color:#dbe6f2;font:9px 'DM Mono',monospace}.sceneBadge i{width:6px;height:6px;border-radius:50%;background:var(--accent);box-shadow:0 0 0 4px color-mix(in srgb,var(--accent) 18%,transparent)}.sceneCallout{position:absolute;z-index:2;display:flex;flex-direction:column;gap:2px;color:#e1ebf5;font:8px 'DM Mono',monospace}.sceneCallout>span{display:block;width:54px;height:1px;background:var(--accent);margin-bottom:5px}.sceneCallout i{color:var(--accent);font-style:normal}.sceneCallout b{font-weight:400;color:#b8c6d4}.calloutActor{left:30%;top:45%}.calloutCam{right:14%;top:26%;text-align:right;align-items:end}.sceneToolbox{position:absolute;z-index:3;left:18px;bottom:50px;display:flex;gap:3px;padding:4px;background:rgba(8,13,20,.7);border:1px solid rgba(255,255,255,.14)}.sceneToolbox button{display:flex;align-items:center;gap:5px;border:0;padding:7px 8px;background:transparent;color:#a6b6c7;font:8px 'DM Mono',monospace;cursor:pointer}.sceneToolbox button.active{background:var(--accent);color:#0d1510}.sceneShots{position:absolute;z-index:3;right:18px;bottom:15px;left:18px;display:flex;align-items:center;gap:5px;border-top:1px solid rgba(224,239,255,.16);padding-top:8px}.sceneShots button{display:flex;align-items:center;gap:5px;border:0;background:transparent;color:#8da0b3;font:8px 'DM Mono',monospace;cursor:pointer}.sceneShots button span{color:var(--accent)}.sceneShots button.active{color:#fff}.dragHint{display:flex;align-items:center;gap:5px;margin-left:auto;color:#7f91a4;font:8px 'DM Mono',monospace}
.sceneMinimal .sceneCoordinates,.sceneMinimal .sceneBadge,.sceneMinimal .sceneCallout,.sceneMinimal .sceneShots{display:none}
@media(max-width:620px){.sceneCallout,.dragHint{display:none}.sceneCoordinates{font-size:8px}.sceneShots button{min-height:32px}.sceneStage{min-height:280px}}
</style>
