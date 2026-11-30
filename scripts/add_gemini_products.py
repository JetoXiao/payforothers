"""Append the four requested Gemini plans and import them through admin APIs.

No real CDK purchase is performed. Credentials come from environment/local access
files; backups stay on the server. Existing catalog entries must match snapshots.
"""
import http.client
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

OUT = ROOT / 'output/operations/gemini-20261201'
ASSETS = ROOT / 'output/imagegen/gemini-20261201'
REMOTE = '/opt/gptpaynow-autnine'
ENTRIES = json.loads((ROOT / 'deploy/autnine-bridge/gemini-products.json').read_text(encoding='utf-8'))


def command(ssh, cmd, payload=None, timeout=180):
    stdin, stdout, stderr = ssh.exec_command(cmd, timeout=timeout)
    if payload is not None:
        stdin.write(payload)
        stdin.channel.shutdown_write()
    # Deployment commands write combined output to avoid SSH stderr buffering.
    result = stdout.read().decode('utf-8', 'replace')
    error = stderr.read().decode('utf-8', 'replace')
    if stdout.channel.recv_exit_status():
        raise RuntimeError(f'Remote command failed: {result[-1500:]} {error[-1500:]}')
    return result


def upload(ssh, token, path):
    boundary = '----GptPayNowGemini' + str(time.time_ns())
    body = (f'--{boundary}\r\nContent-Disposition: form-data; name="scene"\r\n\r\nproduct\r\n'
            f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="{path.name}"\r\n'
            'Content-Type: image/webp\r\n\r\n').encode() + path.read_bytes() + f'\r\n--{boundary}--\r\n'.encode()
    conn = http.client.HTTPConnection('127.0.0.1', 18003, timeout=90)
    conn.sock = ssh.get_transport().open_channel('direct-tcpip', ('127.0.0.1', 18003), ('127.0.0.1', 0))
    try:
        conn.request('POST', '/api/v1/admin/upload', body, {
            'Authorization': 'Bearer ' + token, 'Content-Type': 'multipart/form-data; boundary=' + boundary,
        })
        response = conn.getresponse()
        result = json.loads(response.read())
        if response.status != 200 or result.get('status_code') != 0:
            raise RuntimeError('Product image upload failed: ' + str(result.get('msg')))
        return result['data']['url']
    finally:
        conn.close()


def main():
    for entry in ENTRIES:
        for kind in ('home', 'detail'):
            assert (ASSETS / f'{entry["slug"]}-{kind}-no-region.webp').is_file()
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
        before_products = call('GET', '/admin/products?page_size=200')
        (OUT / 'products-before.json').write_text(json.dumps(before_products, ensure_ascii=False, indent=2), encoding='utf-8')
        live_catalog = command(ssh, 'sudo -n cat ' + REMOTE + '/catalog.json')
        live_bridge = command(ssh, 'sudo -n cat ' + REMOTE + '/bridge.py')
        expected = (OUT / 'server-before-catalog.json').read_text(encoding='utf-8')
        expected_bridge = (OUT / 'server-before-bridge.py').read_text(encoding='utf-8')
        catalog = json.loads(expected)
        existing_ids = {item['product']['id'] for item in catalog}
        existing_skus = {sku['id'] for item in catalog for sku in item['product']['skus']}
        assert not existing_ids.intersection(item['product']['id'] for item in ENTRIES)
        assert not existing_skus.intersection(sku['id'] for item in ENTRIES for sku in item['product']['skus'])
        catalog.extend([{key: value for key, value in item.items() if key != 'retail_price'} for item in ENTRIES])
        assert json.loads(live_catalog) in (json.loads(expected), catalog), 'Live catalog changed; inspect before deploying'
        assert live_bridge in (expected_bridge, (ROOT / 'deploy/autnine-bridge/bridge.py').read_text(encoding='utf-8')), 'Live bridge changed; inspect before deploying'
        new_catalog = json.dumps(catalog, ensure_ascii=False, indent=2) + '\n'
        (OUT / 'catalog-with-gemini.json').write_text(new_catalog, encoding='utf-8')
        backup = REMOTE + '/backups/gemini-' + time.strftime('%Y%m%d-%H%M%S')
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
        # Copy only the reviewed bridge file and append-only catalog.
        for name, data in [('bridge.py', (ROOT / 'deploy/autnine-bridge/bridge.py').read_text(encoding='utf-8')), ('catalog.json', new_catalog)]:
            target = REMOTE + '/' + name
            print(command(ssh, 'sudo -n tee ' + shlex.quote(target) + ' >/dev/null', data), end='')
        print(command(ssh, 'sudo -n sh -c ' + shlex.quote(f'cd {REMOTE} && docker compose -f compose.yml up -d --build bridge 2>&1'), timeout=300), flush=True)
        for attempt in range(15):
            try:
                command(ssh, 'sudo -n docker exec gptpaynow-autnine-bridge-1 python -c "import urllib.request;urllib.request.urlopen(\'http://127.0.0.1:8080/health\',timeout=3)"')
                break
            except RuntimeError:
                if attempt == 14:
                    raise
                time.sleep(2)
        call('POST', '/admin/site-connections/1/ping')
        categories = call('GET', '/admin/categories')
        category = next((x for x in categories if x['slug'] == 'gemini'), None)
        if category is None:
            category = call('POST', '/admin/categories', {'parent_id': 0, 'slug': 'gemini',
                'name': {'zh-CN': 'Gemini', 'zh-TW': 'Gemini', 'en-US': 'Gemini'}, 'sort_order': 20})
        result = {'category_id': category['id'], 'backup': backup, 'products': []}
        for index, entry in enumerate(ENTRIES):
            mappings = call('GET', '/admin/product-mappings?page_size=200')
            mapping = next((m for m in mappings if m['connection_id'] == 1 and m['upstream_product_id'] == entry['product']['id']), None)
            if mapping is None:
                mapping = call('POST', '/admin/product-mappings/import', {'connection_id': 1,
                    'upstream_product_id': entry['product']['id'], 'category_id': category['id'], 'slug': entry['slug']})
            pid = mapping['local_product_id']
            p = call('GET', f'/admin/products/{pid}')
            assert p['slug'] == entry['slug'], 'Mapped slug mismatch'
            images = [upload(ssh, token, ASSETS / f'{entry["slug"]}-{kind}-no-region.webp') for kind in ('home', 'detail')]
            body = {key: p.get(key) for key in ('category_id', 'slug', 'seo_meta', 'title', 'description', 'content', 'tags')}
            body.update(images=images, price_amount=entry['retail_price'], cost_price_amount=float(entry['product']['price_amount']),
                purchase_type='guest', min_purchase_quantity=1, max_purchase_quantity=1, stock_display_mode='status',
                fulfillment_type='upstream', local_manual_fulfillment=False, manual_stock_total=0,
                is_active=False, is_affiliate_enabled=False, sort_order=45-index, payment_channel_ids=[],
                instructions={'zh-CN':'请在订单详情复制卡密，前往 https://966qjy.xyz 按 Gemini 指引兑换；电脑 Chrome，会员不可覆盖。Antigravity 资格以账号为准。',
                    'zh-TW':'請在訂單詳情複製卡密，至 https://966qjy.xyz 按 Gemini 指引兌換；電腦 Chrome，會員不可覆蓋。',
                    'en-US':'Copy your CDK from the order and follow the Gemini instructions at https://966qjy.xyz using desktop Chrome. No active Google AI subscription.'},
                skus=[{'id': sku['id'], 'sku_code': sku['sku_code'], 'spec_values': sku.get('spec_values') or {},
                    'price_amount': entry['retail_price'], 'cost_price_amount': float(entry['product']['price_amount']),
                    'is_active': True, 'manual_stock_total': 0} for sku in p['skus']])
            call('PUT', f'/admin/products/{pid}', body)
            call('POST', f'/admin/product-mappings/{mapping["id"]}/sync')
            check = call('GET', f'/admin/products/{pid}')
            assert float(check['price_amount']) == entry['retail_price'] and check['images'] == images
            assert check['category_id'] == category['id'] and check['is_mapped']
            result['products'].append({'id': pid, 'slug': entry['slug'], 'mapping_id': mapping['id'],
                'upstream_product_id': entry['product']['id'], 'plan_code': entry['plan_code'], 'images': images,
                'price': entry['retail_price'], 'sku_ids': [sku['id'] for sku in check['skus']]})
            (OUT / 'migration-result.json').write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding='utf-8')
            print('READY', entry['slug'], pid, entry['retail_price'], flush=True)
        # Publish after all four drafts have passed validation.
        for p in result['products']:
            call('PATCH', f'/admin/products/{p["id"]}', {'is_active': True})
        before_by_id = {p['id']: p for p in before_products}
        for old_id, old in before_by_id.items():
            current = call('GET', f'/admin/products/{old_id}')
            for field in ('slug', 'category_id', 'title', 'description', 'content', 'images', 'price_amount', 'is_active'):
                assert current.get(field) == old.get(field), f'Existing product {old_id} changed: {field}'
        print('PUBLISHED', json.dumps(result, ensure_ascii=False), flush=True)
    finally:
        ssh.close()


if __name__ == '__main__':
    main()
