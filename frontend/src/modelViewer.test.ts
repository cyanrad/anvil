import { Box3 } from 'three';
import { fitDistance, parseModel } from './modelViewer.ts';

const bytes = (value: string) => new TextEncoder().encode(value).buffer;

async function checkTriangle(mime: string, data: ArrayBuffer) {
  const object = await parseModel(mime, data);
  const box = new Box3().setFromObject(object, true);
  if (box.min.length() !== 0 || box.max.x !== 1 || box.max.y !== 1 || box.max.z !== 0) {
    throw new Error(`Unexpected ${mime} triangle bounds`);
  }
}

await checkTriangle('model/obj', bytes('mtllib ignore.mtl\nv 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3'));
await checkTriangle('model/stl', bytes(`solid test
  facet normal 0 0 1
    outer loop
      vertex 0 0 0
      vertex 1 0 0
      vertex 0 1 0
    endloop
  endfacet
endsolid test`));

const positions = new Float32Array([0, 0, 0, 1, 0, 0, 0, 1, 0]);
const gltf = {
  asset: { version: '2.0' },
  scenes: [{ nodes: [0] }],
  nodes: [{ mesh: 0 }],
  meshes: [{ primitives: [{ attributes: { POSITION: 0 } }] }],
  accessors: [{ bufferView: 0, componentType: 5126, count: 3, type: 'VEC3', min: [0,0,0], max: [1,1,0] }],
  bufferViews: [{ buffer: 0, byteLength: positions.byteLength }],
  buffers: [{ byteLength: positions.byteLength }],
};
const json = JSON.stringify(gltf);
const padded = bytes(json.padEnd(Math.ceil(json.length / 4) * 4));
const glb = new ArrayBuffer(28 + padded.byteLength + positions.byteLength);
new Uint32Array(glb, 0, 5).set([0x46546c67, 2, glb.byteLength, padded.byteLength, 0x4e4f534a]);
new Uint8Array(glb, 20).set(new Uint8Array(padded));
new Uint32Array(glb, 20 + padded.byteLength, 2).set([positions.byteLength, 0x004e4942]);
new Float32Array(glb, 28 + padded.byteLength).set(positions);
await checkTriangle('model/gltf-binary', glb);

for (const uri of ['mesh.bin', 'https://example.invalid/test', 'file:///C:/file', 'blob:foreign']) {
  const data = bytes(JSON.stringify({ ...gltf, buffers: [{ uri, byteLength: 36 }] }));
  let blocked = false;
  try {
    await parseModel('model/gltf+json', data);
  } catch (error) {
    blocked = error instanceof Error && error.message.includes('embedded');
  }
  if (!blocked) throw new Error(`External resource should be blocked: ${uri}`);
}

if (!(fitDistance(0.5, 36) > fitDistance(1, 36) && fitDistance(1, 36) === fitDistance(2, 36))) {
  throw new Error('Fit should use the narrower field of view');
}
