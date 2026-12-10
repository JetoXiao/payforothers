import hashlib
import hmac
import json
import sqlite3
import tempfile
import time
import unittest
from pathlib import Path
from cryptography.fernet import Fernet
from bridge import Bridge, Failure

class BridgeTest(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory()
        root=Path(self.temp.name)
        self.shop=root/'shop.db'
        with sqlite3.connect(self.shop) as db:
            db.executescript('''
            CREATE TABLE orders(id INTEGER,order_no TEXT,status TEXT,paid_at TEXT,refunded_amount TEXT,deleted_at TEXT);
            CREATE TABLE order_items(order_id INTEGER,product_id INTEGER,sku_id INTEGER,quantity INTEGER,fulfillment_type TEXT,cost_price TEXT,deleted_at TEXT);
            CREATE TABLE sku_mappings(local_sku_id INTEGER,product_mapping_id INTEGER,upstream_sku_id INTEGER,deleted_at TEXT);
            CREATE TABLE product_mappings(id INTEGER,local_product_id INTEGER,upstream_product_id INTEGER,connection_id INTEGER,is_active INTEGER,deleted_at TEXT);
            CREATE TABLE site_connections(id INTEGER,base_url TEXT,status TEXT,deleted_at TEXT);
            CREATE TABLE procurement_orders(local_order_id INTEGER,trace_id TEXT,deleted_at TEXT);
            INSERT INTO orders VALUES(1,'ORDER-TEST-001','paid','2026-10-08','0',NULL);
            INSERT INTO order_items VALUES(1,7,17,1,'upstream','35.00',NULL);
            INSERT INTO sku_mappings VALUES(17,1,5,NULL);
            INSERT INTO product_mappings VALUES(1,7,5,1,1,NULL);
            INSERT INTO site_connections VALUES(1,'http://autnine-bridge:8080','active',NULL);
            INSERT INTO procurement_orders VALUES(1,'TRACE-001',NULL);
            ''')
        db.close()
        self.catalog=[{'plan_code':'GO','country':'EG','product':{'id':5,'price_amount':'35.00','skus':[{'id':5}]}}]
        self.key=Fernet.generate_key()
        self.app=Bridge(root/'bridge.db',self.shop,self.catalog,'TEST-KEY','shared',self.key)
        self.posts=[]
        self.plan_price=35
        self.response={'count':1,'batch_id':'TEST-BATCH','total_cost_cny':35,'items':[{'cdk':'TEST-CODE-NOT-REAL','plan_code':'GO'}]}
        def request(method,path,body=None,idem=None):
            if path=='/plans':return [{'code':'GO','country':'EG','product_type':'subscription','unit_price_cny':self.plan_price,'can_generate':True}]
            if path=='/wallet':return {'available_cny':100,'currency':'CNY'}
            self.posts.append((body,idem))
            return self.response
        self.app.request=request
        self.body={'sku_id':5,'quantity':1,'downstream_order_no':'ORDER-TEST-001','trace_id':'TRACE-001'}

    def tearDown(self):self.temp.cleanup()
    def assertFailure(self, body, code):
        with self.assertRaises(Failure) as e:self.app.create(body)
        self.assertEqual(e.exception.code,code)

    def test_paid_delivery_and_idempotency(self):
        first=self.app.create(self.body);second=self.app.create(self.body)
        self.assertEqual(first,second);self.assertEqual(len(self.posts),1)
        detail=self.app.order(first['order_id'])
        self.assertEqual(detail['fulfillment']['payload'],'TEST-CODE-NOT-REAL')
        with self.app.db() as db:
            self.assertNotIn(b'TEST-CODE',db.execute('SELECT payload FROM purchases').fetchone()[0])

    def test_unpaid_rejected_without_purchase(self):
        with sqlite3.connect(self.shop) as db:db.execute("UPDATE orders SET status='pending_payment',paid_at=NULL")
        db.close()
        self.assertFailure(self.body,'order_unpaid');self.assertFalse(self.posts)

    def redemption_setup(self, status='used'):
        number = self.app.create(self.body)['order_id']
        self.status_calls = []
        self.status_response = {'items': [{
            'cdk': 'TEST-CODE-NOT-REAL', 'batch_id': 'TEST-BATCH', 'status': status,
            'used_at': '2026-12-10T07:58:04.189712' if status == 'used' else None,
            'bound_email': 'private@example.com', 'plan_label': 'GO',
        }], 'total': 1}
        def request(method, path, body=None, idem=None, **kwargs):
            self.assertEqual(method, 'GET')
            self.assertIsNone(body)
            self.assertIn('batch_id=TEST-BATCH', path)
            self.status_calls.append(path)
            return self.status_response
        self.app.request = request
        return number

    def test_redemption_readonly_masked_and_cached(self):
        number = self.redemption_setup()
        result = self.app.redemption(number)
        self.assertTrue(result['supported'])
        self.assertEqual(result['cards'][0]['status'], 'used')
        self.assertEqual(result['cards'][0]['used_at'], '2026-12-10T07:58:04.189712+00:00')
        self.assertNotIn('TEST-CODE-NOT-REAL', json.dumps(result))
        self.assertNotIn('private@example.com', json.dumps(result))
        self.assertEqual(result, self.app.redemption(number))
        self.assertEqual(len(self.status_calls), 1)
        self.assertEqual(len(self.posts), 1)
        self.assertEqual(self.app.order(number)['fulfillment']['payload'], 'TEST-CODE-NOT-REAL')

    def test_redemption_available_and_missing_are_distinct(self):
        number = self.redemption_setup('available')
        self.assertEqual(self.app.redemption(number)['cards'][0]['status'], 'unused')
        self.app.redemption_cache.clear()
        self.status_response['items'][0]['cdk'] = 'A-DIFFERENT-CODE'
        self.assertEqual(self.app.redemption(number)['cards'][0]['status'], 'unknown')

    def test_redemption_rejects_wrong_batch_and_duplicates(self):
        number = self.redemption_setup()
        self.status_response['items'][0]['batch_id'] = 'OTHER-BATCH'
        with self.assertRaises(Failure): self.app.redemption(number)
        self.status_response['items'][0]['batch_id'] = 'TEST-BATCH'
        self.status_response['items'] *= 2
        with self.assertRaises(Failure): self.app.redemption(number)
        self.assertFalse(self.app.redemption_cache)

    def test_redemption_pagination_matches_each_purchased_card(self):
        number = self.redemption_setup()
        with self.app.db() as db:
            payload = {**self.response, 'items': self.response['items'] + [{'cdk': 'SECOND-SECRET-CODE'}]}
            db.execute('UPDATE purchases SET payload=? WHERE id=?', (self.app.cipher.encrypt(json.dumps(payload).encode()), number))
        def request(method, path, body=None, idem=None, **kwargs):
            self.assertEqual(method, 'GET')
            second = 'page=2&' in path
            return {'total': 2, 'items': [{'cdk': 'SECOND-SECRET-CODE' if second else 'TEST-CODE-NOT-REAL',
                                         'batch_id': 'TEST-BATCH', 'status': 'available' if second else 'used'}]}
        self.app.request = request
        result = self.app.redemption(number)
        self.assertEqual([c['status'] for c in result['cards']], ['used', 'unused'])

    def test_redemption_failure_is_not_unused_or_cached(self):
        number = self.redemption_setup()
        def unavailable(*args, **kwargs): raise Failure('upstream_unavailable', 'Unavailable', 503)
        self.app.request = unavailable
        with self.assertRaises(Failure): self.app.redemption(number)
        self.assertFalse(self.app.redemption_cache)

    def test_redemption_unknown_and_not_delivered(self):
        with self.assertRaises(Failure) as e: self.app.redemption(999)
        self.assertEqual(e.exception.status, 404)
        number = self.redemption_setup('new_unrecognized_status')
        self.assertEqual(self.app.redemption(number)['cards'][0]['status'], 'unknown')
        with self.app.db() as db: db.execute("UPDATE purchases SET state='pending' WHERE id=?", (number,))
        self.assertEqual(self.app.redemption(number)['reason'], 'not_delivered')

    def test_quantity_trace_and_credentials_rejected(self):
        for body in [{**self.body,'quantity':2},{**self.body,'trace_id':'WRONG'},{**self.body,'manual_form_data':{'session':'secret'}}]:
            self.assertFailure(body,'invalid_request')
        self.assertFalse(self.posts)

    def test_cost_increase_rejected(self):
        self.plan_price=40
        self.assertFailure(self.body,'price_changed');self.assertFalse(self.posts)

    def test_wrong_response_quarantined(self):
        self.response['items'][0]['plan_code']='PLUS'
        self.assertFailure(self.body,'manual_review')
        self.assertFailure(self.body,'manual_review');self.assertEqual(len(self.posts),1)

    def test_timeout_retries_same_body_and_key_after_restart(self):
        original=self.app.request
        def timeout(method,path,body=None,idem=None):
            if method=='POST':
                self.posts.append((body,idem));raise Failure('upstream_unavailable','timeout',503)
            return original(method,path,body,idem)
        self.app.request=timeout
        self.assertFailure(self.body,'upstream_unavailable')
        self.app=Bridge(self.app.state,self.shop,self.catalog,'TEST-KEY','shared',self.key)
        self.app.request=original
        self.app.create(self.body)
        self.assertEqual(self.posts[0],self.posts[1])

    def test_auth_invalid_and_stale(self):
        raw=b'{}';ts=int(time.time());path='/api/v1/upstream/orders'
        signature=hmac.new(b'shared',f'POST\n{path}\n{ts}\n{hashlib.md5(raw).hexdigest()}'.encode(),hashlib.sha256).hexdigest()
        headers={'Dujiao-Next-Api-Key':'gptpaynow-autnine','Dujiao-Next-Timestamp':str(ts),'Dujiao-Next-Signature':signature}
        self.app.authorize('POST',path,headers,raw)
        with self.assertRaises(Failure):self.app.authorize('POST',path,headers,b'{"x":1}')
        headers['Dujiao-Next-Timestamp']='1'
        with self.assertRaises(Failure):self.app.authorize('POST',path,headers,raw)

    def test_region_change_hides_inventory(self):
        self.catalog[0]['country']='IN'
        self.assertEqual(self.app.products()[0]['skus'][0]['stock_quantity'],0)

    def credit_setup(self, credits=250, cost=72, quantity=1):
        entry=json.loads(Path(__file__).with_name('codex-credits.json').read_text(encoding='utf-8'))
        self.app.catalog=[entry]
        self.credit_entry=entry
        self.credit_plans=[{'code':'CREDIT','country':'','provider':'openai','product_type':'credit','can_generate':True,
                            'credit_tiers':[{'credit_quantity':250,'unit_price_cny':72,'can_generate':True},
                                            {'credit_quantity':500,'unit_price_cny':140,'can_generate':True},
                                            {'credit_quantity':1000,'unit_price_cny':273,'can_generate':True}]}]
        sku=6 if credits==250 else 7
        with sqlite3.connect(self.shop) as db:
            db.execute('UPDATE order_items SET cost_price=?,quantity=?',(str(cost),quantity))
            db.execute('UPDATE product_mappings SET upstream_product_id=6')
            db.execute('UPDATE sku_mappings SET upstream_sku_id=?',(sku,))
        db.close()
        self.response={'count':quantity,'batch_id':'TEST-CREDIT','total_cost_cny':cost*quantity,
                       'items':[{'cdk':f'TEST-CREDIT-{i}','plan_code':'CREDIT','credit_quantity':credits} for i in range(quantity)]}
        def request(method,path,body=None,idem=None):
            if path=='/plans':return self.credit_plans
            if path=='/wallet':return {'available_cny':1000}
            self.posts.append((body,idem))
            return self.response
        self.app.request=request
        return {**self.body,'sku_id':sku,'quantity':quantity}

    def test_credit_catalog_includes_only_requested_skus(self):
        self.credit_setup()
        product=self.app.products()[0]
        self.assertEqual([s['id'] for s in product['skus']],[6,7])
        self.assertEqual([s['credit_quantity'] for s in product['skus']],[250,500])
        self.assertEqual([s['stock_quantity'] for s in product['skus']],[13,7])
        self.assertEqual([s['price_amount'] for s in product['skus']],['72','140'])

    def test_credit_250_delivery_and_idempotency(self):
        body=self.credit_setup()
        result=self.app.create(body)
        self.assertEqual(self.app.create(body),result)
        self.assertEqual(len(self.posts),1)
        payload=self.posts[0][0]
        self.assertEqual((payload['plan_code'],payload['credit_quantity'],payload['count']),('CREDIT',250,1))
        self.assertEqual(self.app.order(result['order_id'])['fulfillment']['payload'],'TEST-CREDIT-0')

    def test_credit_500_uses_selected_sku_price_and_quantity(self):
        body=self.credit_setup(500,140,2)
        result=self.app.create(body)
        self.assertEqual(self.posts[0][0]['credit_quantity'],500)
        self.assertEqual(self.posts[0][0]['count'],2)
        self.assertEqual(result['amount'],'280')

    def test_credit_missing_or_disabled_tier_hides_stock(self):
        body=self.credit_setup(500,140)
        self.credit_plans[0]['credit_tiers'][1]['can_generate']=False
        self.assertEqual(self.app.products()[0]['skus'][1]['stock_quantity'],0)
        self.assertFailure(body,'insufficient_balance')
        self.assertFalse(self.posts)
        self.credit_plans[0]['credit_tiers']=self.credit_plans[0]['credit_tiers'][:1]
        self.assertEqual(self.app.products()[0]['skus'][1]['stock_quantity'],0)

    def test_credit_cost_increase_blocks_purchase(self):
        body=self.credit_setup(500,140)
        self.credit_plans[0]['credit_tiers'][1]['unit_price_cny']=141
        self.assertFailure(body,'price_changed')
        self.assertFalse(self.posts)

    def test_credit_mismatched_delivery_is_quarantined(self):
        body=self.credit_setup(500,140)
        self.response['items'][0]['credit_quantity']=250
        self.assertFailure(body,'manual_review')
        self.assertFailure(body,'manual_review')
        self.assertEqual(len(self.posts),1)

    def test_credit_changed_configuration_does_not_replay(self):
        body=self.credit_setup()
        self.app.create(body)
        self.credit_entry['product']['skus'][0]['credit_quantity']=500
        self.assertFailure(body,'idempotency_conflict')
        self.assertEqual(len(self.posts),1)

    def test_credit_timeout_restart_reuses_saved_payload(self):
        body=self.credit_setup(500,140)
        original=self.app.request
        def timeout(method,path,body=None,idem=None):
            if method=='POST':
                self.posts.append((body,idem));raise Failure('upstream_unavailable','timeout',503)
            return original(method,path,body,idem)
        self.app.request=timeout
        self.assertFailure(body,'upstream_unavailable')
        self.app=Bridge(self.app.state,self.shop,self.app.catalog,'TEST-KEY','shared',self.key)
        self.app.request=original
        self.app.create(body)
        self.assertEqual(self.posts[0],self.posts[1])

    def test_gemini_catalog_routes_each_monthly_plan(self):
        catalog=json.loads(Path(__file__).with_name('gemini-products.json').read_text(encoding='utf-8'))
        expected=[(27,32,'GEMINI_PLUS_MONTH','JP',39,49),(29,34,'GEMINI_PRO_MONTH','PH',130,169),
                  (31,36,'GEMINI_ULTRA_20TB','JP',640,749),(32,37,'GEMINI_ULTRA_30TB','US',1400,1580)]
        self.assertEqual(len(catalog),len(expected))
        for entry,(pid,sku,plan,country,cost,retail) in zip(catalog,expected):
            with self.subTest(plan=plan):
                self.assertEqual((entry['product']['id'],entry['plan_code'],entry['country'],entry['retail_price']),
                                 (pid,plan,country,retail))
                self.assertEqual([s['id'] for s in entry['product']['skus']],[sku])
                self.app.catalog=[entry]
                order='ORDER-TEST-'+plan
                with sqlite3.connect(self.shop) as db:
                    db.execute('UPDATE orders SET order_no=?',(order,))
                    db.execute('UPDATE order_items SET cost_price=?',(str(cost),))
                    db.execute('UPDATE product_mappings SET upstream_product_id=?',(pid,))
                    db.execute('UPDATE sku_mappings SET upstream_sku_id=?',(sku,))
                db.close()
                posts=[]
                def request(method,path,body=None,idem=None):
                    if path=='/plans':return [{'code':plan,'country':country,'provider':'google','product_type':'subscription',
                                              'unit_price_cny':cost,'can_generate':True}]
                    if path=='/wallet':return {'available_cny':10000,'currency':'CNY'}
                    self.assertEqual((method,path),('POST','/cdks/batches'))
                    self.assertEqual(body['plan_code'],plan)
                    posts.append((body,idem))
                    return {'count':1,'batch_id':'TEST-'+plan,'total_cost_cny':cost,
                            'items':[{'cdk':'TEST-NOT-REAL-'+plan,'plan_code':plan}]}
                self.app.request=request
                body={**self.body,'sku_id':sku,'downstream_order_no':order}
                first=self.app.create(body)
                self.assertEqual(self.app.create(body),first)
                self.assertEqual(len(posts),1)
                self.assertEqual(self.app.order(first['order_id'])['fulfillment']['payload'],'TEST-NOT-REAL-'+plan)

    def test_pro_catalog_routes_to_matching_plan_and_delivers_once(self):
        catalog=json.loads(Path(__file__).with_name('catalog.json').read_text(encoding='utf-8'))
        for pid,sku,local,plan,country,price in [(2,2,9,'PRO5X','EG',610),(19,22,15,'PRO5X_IOS','US',605)]:
            with self.subTest(plan=plan):
                entry=next(x for x in catalog if x['product']['id']==pid)
                self.assertEqual((entry['plan_code'],entry['country']),(plan,country))
                self.assertEqual([s['id'] for s in entry['product']['skus']],[sku])
                self.app.catalog=[entry]
                number='ORDER-TEST-'+plan
                with sqlite3.connect(self.shop) as db:
                    db.execute('UPDATE orders SET order_no=?',(number,))
                    db.execute('UPDATE order_items SET product_id=?,sku_id=?,cost_price=?',(local,local,str(price)))
                    db.execute('UPDATE product_mappings SET local_product_id=?,upstream_product_id=?',(local,pid))
                    db.execute('UPDATE sku_mappings SET local_sku_id=?,upstream_sku_id=?',(local,sku))
                db.close()
                posts=[]
                def request(method,path,body=None,idem=None):
                    if path=='/plans':return [{'code':plan,'country':country,'product_type':'subscription','unit_price_cny':price,'can_generate':True}]
                    if path=='/wallet':return {'available_cny':2200,'currency':'CNY'}
                    self.assertEqual((method,path),('POST','/cdks/batches'))
                    self.assertEqual(body['plan_code'],plan)
                    posts.append((body,idem))
                    return {'count':1,'batch_id':'TEST-'+plan,'total_cost_cny':price,'items':[{'cdk':'TEST-NOT-REAL-'+plan,'plan_code':plan}]}
                self.app.request=request
                body={**self.body,'sku_id':sku,'downstream_order_no':number}
                first=self.app.create(body)
                self.assertEqual(self.app.create(body),first)
                self.assertEqual(len(posts),1)
                fulfillment=self.app.order(first['order_id'])['fulfillment']
                self.assertEqual(fulfillment['status'],'delivered')
                self.assertEqual(fulfillment['payload'],'TEST-NOT-REAL-'+plan)

if __name__=='__main__':unittest.main()
