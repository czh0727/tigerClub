USE tigerclub;

INSERT INTO category(id, parent_id, name, sort_no, status)
VALUES
  (100, 0, '数码外设', 1, 1),
  (101, 100, '键盘', 1, 1),
  (102, 100, '耳机', 2, 1),
  (200, 0, '摄影器材', 2, 1),
  (201, 200, '镜头', 1, 1),
  (300, 0, '潮玩周边', 3, 1)
ON DUPLICATE KEY UPDATE name = VALUES(name), sort_no = VALUES(sort_no), status = VALUES(status);

INSERT INTO city_config(id, city_code, city_name, province_code, province_name, sort_no, status)
VALUES
  (1, '310000', '上海', '310000', '上海市', 1, 1),
  (2, '110000', '北京', '110000', '北京市', 2, 1),
  (3, '440100', '广州', '440000', '广东省', 3, 1),
  (4, '440300', '深圳', '440000', '广东省', 4, 1),
  (5, '330100', '杭州', '330000', '浙江省', 5, 1)
ON DUPLICATE KEY UPDATE city_name = VALUES(city_name), sort_no = VALUES(sort_no), status = VALUES(status);
