"""Publish only the 250/500 Codex credit SKUs; never creates a paid order."""
import copy
import hashlib
import json
import os
from pathlib import Path
import shlex
import sys
import time

import paramiko

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'deploy/autnine-bridge'))
from manage import api, login
from add_gemini_products import upload, command

OUT = ROOT / 'output/operations/codex-credits-20261208'
ASSETS = ROOT / 'output/imagegen/codex-credits-20261208'
REMOTE = '/opt/gptpaynow-autnine'


def main():
    entry = json.loads((ROOT / 'deploy/autnine-bridge/codex-credits.json').read_text(encoding='utf-8'))
    bridge = (ROOT / 'deploy/autnine-bridge/bridge.py').read_text(encoding='utf-8')
    baseline = (OUT / 'server-before-catalog.json').read_bytes()
    old_bridge = (OUT / 'server-before-bridge.py').read_text(encoding='utf-8')
    old_catalog = json.loads(baseline)
    expected_catalog = copy.deepcopy(old_catalog)
    assert entry['product']['id'] not in {x['product']['id'] for x in old_catalog}
    assert not {6, 7}.intersection(s['id'] for x in old_catalog for s in x['product']['skus'])
    expected_catalog.append({k: v for k, v in entry.items() if k != 'retail_prices'})
    for kind in ('home', 'detail'):
        assert (ASSETS / f'codex-credits-{kind}.webp').is_file()
    ssh = paramiko.SSHClient()
    ssh.load_system_host_keys()
    ssh.set_missing_host_key_policy(paramiko.AutoAddPolicy())
    ssh.connect(os.environ.get('DEPLOY_HOST', '43.163.239.213'), username=os.environ.get('DEPLOY_USER', 'ubuntu'),
                password=os.environ['DEPLOY_SSH_PASSWORD'], timeout=20, allow_agent=False, look_for_keys=False)
    try:
        token = login(ssh)
        call = lambda method, path, body=None: api(ssh, method, path, body, token=token)['data']
        connection = call('GET', '/admin/site-connections/1')
        assert connection['base_url'] == 'http://autnine-bridge:8080' and not connection['auto_sync_price']
        existing = call('GET', '/admin/products?page_size=200')
        preserved = {x['id']: call('GET', f'/admin/products/{x["id"]}') for x in existing if x['slug'] != entry['slug']}
        (OUT / 'products-before.json').write_text(json.dumps(preserved, ensure_ascii=False, indent=2), encoding='utf-8')
        live_catalog = command(ssh, 'sudo -n cat ' + REMOTE + '/catalog.json')
        live_bridge = command(ssh, 'sudo -n cat ' + REMOTE + '/bridge.py')
        assert json.loads(live_catalog) in (old_catalog, expected_catalog), 'Live catalog changed; inspect before deploying'
        assert live_bridge in (old_bridge, bridge), 'Live bridge changed; inspect before deploying'
        backup = REMOTE + '/backups/codex-credits-' + time.strftime('%Y%m%d-%H%M%S')
        backup_script = f'''import os,sqlite3,shutil
from pathlib import Path
os.umask(0o077)
b=Path({backup!r});b.mkdir(parents=True,exist_ok=False)
for name in ('bridge.py','catalog.json'):shutil.copy2({REMOTE!r}+'/'+name,b/name)
src=sqlite3.connect('file:/var/lib/docker/volumes/payforothers18003_app_db/_data/dujiao.db?mode=ro',uri=True)
dst=sqlite3.connect(str(b/'shop-before.db'));src.backup(dst);dst.close();src.close()
print('Server backup ready')
'''
        print(command(ssh, 'sudo -n python3 -', backup_script), flush=True)
        # Concurrent catalog edits must not be lost between inspection and write.
        guard = 'import hashlib;from pathlib import Path;assert hashlib.sha256(Path("/opt/gptpaynow-autnine/catalog.json").read_bytes()).hexdigest()==' + repr(hashlib.sha256(live_catalog.encode()).hexdigest())
        command(ssh, 'sudo -n python3 -', guard)
        updated = json.dumps(expected_catalog, ensure_ascii=False, indent=2) + '\n'
        (OUT / 'catalog-with-codex.json').write_text(updated, encoding='utf-8')
        for name, data in [('bridge.py', bridge), ('catalog.json', updated)]:
            command(ssh, 'sudo -n tee ' + shlex.quote(REMOTE + '/' + name) + ' >/dev/null', data)
        print(command(ssh, 'sudo -n sh -c ' + shlex.quote(f'cd {REMOTE} && docker compose -f compose.yml up -d --build bridge 2>&1'), timeout=300)[-2200:], flush=True)
        for attempt in range(15):
            try:
                call('POST', '/admin/site-connections/1/ping')
                break
            except Exception:
                if attempt == 14:
                    raise
                time.sleep(2)
        mappings = call('GET', '/admin/product-mappings?page_size=200')
        mapping = next((m for m in mappings if m['connection_id'] == 1 and m['upstream_product_id'] == 6), None)
        if mapping is None:
            mapping = call('POST', '/admin/product-mappings/import', {'connection_id': 1, 'upstream_product_id': 6,
                'category_id': 1, 'slug': entry['slug']})
        pid = mapping['local_product_id']
        product = call('GET', f'/admin/products/{pid}')
        assert product['slug'] == entry['slug']
        assert {s['sku_code'] for s in product['skus']} == {'CODEX_CREDIT_250', 'CODEX_CREDIT_500'}
        images = [upload(ssh, token, ASSETS / f'codex-credits-{kind}.webp') for kind in ('home', 'detail')]
        body = {k: product.get(k) for k in ('category_id', 'slug', 'seo_meta', 'title', 'description', 'content', 'tags')}
        prices = {'CODEX_CREDIT_250': (88, 72), 'CODEX_CREDIT_500': (168, 140)}
        body.update(images=images, price_amount=88, cost_price_amount=72, purchase_type='guest',
            min_purchase_quantity=1, max_purchase_quantity=1, stock_display_mode='status',
            fulfillment_type='upstream', local_manual_fulfillment=False, manual_stock_total=0,
            is_active=False, is_affiliate_enabled=False, sort_order=46, payment_channel_ids=[],
            instructions={'zh-CN':'在订单详情复制所选额度卡密，至 https://966qjy.xyz 选择 Codex / Credit 项目，按当前指引为本人账号兑换。请核对 250 点或 500 点并确认到账；请勿公开卡密。',
                          'zh-TW':'在訂單詳情複製所選額度卡密，到 https://966qjy.xyz 選 Codex / Credit 項目，依指引儲值本人帳戶並核對到帳。',
                          'en-US':'Copy your selected credit CDK from the order and follow the Codex / Credit instructions at https://966qjy.xyz. Verify the selected 250/500-credit tier and the credited balance.'},
            skus=[{'id': s['id'], 'sku_code': s['sku_code'], 'spec_values': s.get('spec_values') or {},
                   'price_amount': prices[s['sku_code']][0], 'cost_price_amount': prices[s['sku_code']][1],
                   'is_active': True, 'manual_stock_total': 0,
                   'sort_order': 2 if s['sku_code'] == 'CODEX_CREDIT_250' else 1} for s in product['skus']])
        call('PUT', f'/admin/products/{pid}', body)
        call('POST', f'/admin/product-mappings/{mapping["id"]}/sync')
        check = call('GET', f'/admin/products/{pid}')
        assert check['images'] == images and float(check['price_amount']) == 88 and check['is_mapped']
        assert len(check['skus']) == 2
        for sku in check['skus']:
            assert float(sku['price_amount']) == prices[sku['sku_code']][0]
        mp = call('GET', f'/admin/product-mappings/{mapping["id"]}')
        assert {s['upstream_sku_id'] for s in mp['sku_mappings']} == {6, 7}
        assert all(s['upstream_stock'] > 0 for s in mp['sku_mappings']), 'Credit tier unavailable; leave as draft'
        call('PATCH', f'/admin/products/{pid}', {'is_active': True})
        for old_id, before in preserved.items():
            after = call('GET', f'/admin/products/{old_id}')
            for field in ('slug','category_id','title','description','content','images','price_amount','is_active'):
                assert after.get(field) == before.get(field), f'Unexpected existing product change: {old_id} {field}'
        result = {'id': pid, 'slug': entry['slug'], 'mapping_id': mapping['id'], 'upstream_product_id': 6,
                  'images': images, 'skus': [{'id': s['id'], 'code': s['sku_code'], 'price': s['price_amount']} for s in check['skus']]}
        (OUT / 'migration-result.json').write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding='utf-8')
        print('PUBLISHED', json.dumps(result, ensure_ascii=False), flush=True)
    finally:
        ssh.close()


if __name__ == '__main__':
    main()
