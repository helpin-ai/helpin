import { getStore } from '@netlify/blobs';
import { serveRetainedAsset, storeName } from '../asset-archive.mjs';

export default function retainedAsset(request) {
  return serveRetainedAsset(request, getStore({ name: storeName, consistency: 'strong' }));
}
