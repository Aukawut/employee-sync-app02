# Employee Sync APP02

ซิงก์ข้อมูลพนักงานจาก `DB_USER_MIRROR.dbo.TB_USER_EMPLOYEE` (SQL Server 2022, 10.144.1.101)
ไป Upsert ที่ `DB_ITDATA.dbo.tbl_HRS_Users` (SQL Server 2005, 10.144.1.87) ทุกวัน 07:00 น. และส่งรายงานทางอีเมล

## ทำงานอย่างไร
- อ่านทั้งสองตาราง แล้วเปรียบเทียบใน Go โดยใช้ `UHR_EmpCode` เป็นคีย์ เขียนเฉพาะแถวที่ **เพิ่มใหม่** หรือ **เปลี่ยนแปลง**
  (SQL 2005 ไม่มี `MERGE` จึงใช้ `UPDATE` / `INSERT` ทีละแถว)
- ซิงก์เฉพาะคอลัมน์ที่มีทั้งสองฝั่ง: `AD_UserLogon`, `AD_Mail`, `AD_Phone` (มีแค่ต้นทาง) ไม่ถูกซิงก์,
  `UHR_ResignStaff` (มีแค่ปลายทาง) ไม่ถูกแตะ — รายชื่อคอลัมน์ที่ข้ามจะแสดงในอีเมลทุกครั้ง
- พนักงานที่มีในปลายทางแต่ไม่มีในต้นทาง **ไม่ถูกลบหรือแก้ไข**
- ถ้าต้นทางได้ 0 แถว จะหยุดทันที ไม่เขียนอะไร และส่งเมลแจ้ง ❌
- แถวที่เขียนไม่ผ่าน (เช่น ข้อความยาวเกินคอลัมน์ / วันที่ก่อนปี 1753) จะถูกบันทึกในรายงาน แถวอื่นทำต่อตามปกติ
- รายงานแสดงแค่ **ชื่อคอลัมน์** ที่เปลี่ยน ไม่แสดงค่า (รหัสผ่าน/Token ไม่หลุดไปในเมล)
- ต่อ SQL 2005 แบบ `encrypt=disable` เพราะ SQL 2005 ใช้ TLS 1.0 ซึ่ง Ubuntu 22.04 / Go ไม่รองรับ

## Deploy บน Ubuntu 22.04
```bash
# 1) ติดตั้ง Docker (ครั้งแรกครั้งเดียว)
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker $USER   # logout/login ใหม่

# 2) copy โฟลเดอร์โปรเจกต์ไปที่ server เช่น /opt/employee-sync แล้ว
cd /opt/employee-sync
cp .env.example .env
nano .env            # ใส่รหัสผ่าน DB และตั้ง API_KEY (openssl rand -hex 32)
chmod 600 .env

# 3) ทดสอบแบบไม่เขียนข้อมูล (dry run) — ได้อีเมล [DRY RUN] พร้อมรายการที่จะเปลี่ยน
docker compose build
docker compose run --rm employee-sync -once -dry-run

# 4) เปิดใช้งานจริง + ตั้งให้ start อัตโนมัติทุกครั้งที่เครื่อง boot
sudo ./deploy/install-service.sh
docker compose logs -f
```

### Auto start หลัง Shutdown / Reboot
`install-service.sh` ทำ 3 อย่าง:
1. `systemctl enable docker` — Docker daemon เปิดเองตอน boot
2. ติดตั้ง systemd unit `employee-sync.service` — สั่ง `docker compose up -d` ทุกครั้งที่ boot
   (ทำงานได้แม้เคยสั่ง `docker compose down` ไปแล้ว)
3. compose ตั้ง `restart: always` — container ล่มเองก็ขึ้นใหม่อัตโนมัติ

```bash
sudo systemctl status employee-sync     # ดูสถานะ
sudo systemctl restart employee-sync    # restart
sudo systemctl disable employee-sync    # ยกเลิก auto start
# หลังแก้ .env หรืออัปเดตโค้ด:
docker compose up -d --build
```
ตอน shutdown ระบบจะรอให้รอบซิงก์ที่กำลังทำงานจบก่อน (สูงสุด 60 วินาที)

## API
| Method | Path | Auth | ใช้ทำอะไร |
|---|---|---|---|
| GET | `/api/health` | – | สถานะ, เวลารอบถัดไป, ผลรอบล่าสุด |
| POST | `/api/sync` | `X-API-Key` | สั่งซิงก์ทันที (รอจนเสร็จ ได้รายงาน JSON), `?dry_run=true` = เทียบอย่างเดียว |
| GET | `/api/sync/last` | `X-API-Key` | รายงานเต็มของรอบล่าสุด |

```bash
curl http://localhost:8080/api/health
curl -X POST -H "X-API-Key: $API_KEY" "http://localhost:8080/api/sync?dry_run=true"
curl -X POST -H "X-API-Key: $API_KEY" http://localhost:8080/api/sync
```
ตอบ `409` ถ้ามีรอบกำลังรันอยู่, `401` ถ้า key ไม่ถูก, `500` ถ้ารอบนั้นล้มเหลว

## Schedule
ค่าเริ่มต้น `SYNC_CRON=0 7 * * *` (เวลา `TZ=Asia/Bangkok`) ทำงานภายใน container ไม่ต้องตั้ง crontab ที่เครื่อง
ถ้าอยากใช้ crontab ของ Ubuntu แทน: ตั้ง `SYNC_CRON=off` แล้วเพิ่มใน `crontab -e`
```
0 7 * * * curl -s -X POST -H "X-API-Key: <API_KEY>" http://localhost:8080/api/sync > /dev/null
```

## พัฒนา / ทดสอบ
```bash
go test ./...
go run ./cmd/server -once -dry-run   # ต้อง export ตัวแปรจาก .env ก่อน
```

---

## Source tables (reference)

`Source DB_USER_MIRROR`
SELECT [UHR_EmpCode]
      ,[UHR_Prefix_th]
      ,[UHR_FirstName_th]
      ,[UHR_LastName_th]
      ,[UHR_FullName_th]
      ,[UHR_Prefix_en]
      ,[UHR_FirstName_en]
      ,[UHR_LastName_en]
      ,[UHR_FullName_en]
      ,[UHR_Department]
      ,[UHR_GroupDepartment]
      ,[UHR_POSITION]
      ,[UHR_IDCardCode]
      ,[UHR_ContractNumber]
      ,[UHR_Province]
      ,[UHR_Amphur]
      ,[UHR_Tambon]
      ,[UHR_Birthday]
      ,[UHR_Age]
      ,[UHR_Village]
      ,[UHR_Moo]
      ,[UHR_Street]
      ,[UHR_Email]
      ,[UHR_PersonalEmail]
      ,[UHR_OrgCode]
      ,[UHR_OrgType]
      ,[UHR_OrgName]
      ,[UHR_OrgGroup]
      ,[UHR_Shift]
      ,[UHR_ShiftDetail]
      ,[UHR_TokenKey]
      ,[UHR_MobilePhone]
      ,[UHR_Username]
      ,[UHR_Password]
      ,[UHR_LeaderCode]
      ,[UHR_LeaderCode2]
      ,[UHR_CreateDate]
      ,[UHR_LastDate]
      ,[UHR_Remark1]
      ,[UHR_Remark2]
      ,[UHR_Remark3]
      ,[UHR_ActiveStatus]
      ,[HR_UTypeID]
      ,[UHR_StatusToUse]
      ,[HR_UTypeSection]
      ,[UHR_RFIDCardNo]
      ,[UHR_DateEdit]
      ,[UHR_RFIDRemark]
      ,[UHR_RFIDReal]
      ,[UHR_RFIDRealDate]
      ,[UHR_RFIDRealRemark]
      ,[UHR_Sex]
      ,[UHR_WorkStart]
      ,[UHR_WorkEnd]
      ,[UHR_EffectDate]
      ,[UHR_CuttingSalaryPaymentDate]
      ,[UHR_LeaderCode3]
      ,[UHR_EffectiveDate]
      ,[UHR_HRCDepartmentName]
      ,[UHR_HRCDepartmentID]
      ,[UHR_Company]
      ,[UHR_HRStaff]
      ,[UHR_MDStaff]
      ,[UHR_ReportSpecial]
      ,[UHR_LanguageEn]
      ,[UHR_ITRAD]
      ,[UHR_ITRmail]
      ,[UHR_ITRPhoneNumber]
      ,[UHR_RemarkAddUsers]
      ,[UHR_FileName]
      ,[UHR_FileType]
      ,[UHR_CreateBy]
      ,[UHR_UpdateBy]
      ,[UHR_ResignationDueDate]
      ,[AD_UserLogon]
      ,[AD_Mail]
      ,[AD_Phone]
  FROM [DB_USER_MIRROR].[dbo].[TB_USER_EMPLOYEE]



`Source DB_ITDATA`

  SELECT [UHR_EmpCode]
      ,[UHR_Prefix_th]
      ,[UHR_FirstName_th]
      ,[UHR_LastName_th]
      ,[UHR_FullName_th]
      ,[UHR_Prefix_en]
      ,[UHR_FirstName_en]
      ,[UHR_LastName_en]
      ,[UHR_FullName_en]
      ,[UHR_Department]
      ,[UHR_GroupDepartment]
      ,[UHR_POSITION]
      ,[UHR_IDCardCode]
      ,[UHR_ContractNumber]
      ,[UHR_Province]
      ,[UHR_Amphur]
      ,[UHR_Tambon]
      ,[UHR_Birthday]
      ,[UHR_Age]
      ,[UHR_Village]
      ,[UHR_Moo]
      ,[UHR_Street]
      ,[UHR_Email]
      ,[UHR_PersonalEmail]
      ,[UHR_OrgCode]
      ,[UHR_OrgType]
      ,[UHR_OrgName]
      ,[UHR_OrgGroup]
      ,[UHR_Shift]
      ,[UHR_ShiftDetail]
      ,[UHR_TokenKey]
      ,[UHR_MobilePhone]
      ,[UHR_Username]
      ,[UHR_Password]
      ,[UHR_LeaderCode]
      ,[UHR_LeaderCode2]
      ,[UHR_CreateDate]
      ,[UHR_LastDate]
      ,[UHR_Remark1]
      ,[UHR_Remark2]
      ,[UHR_Remark3]
      ,[UHR_ActiveStatus]
      ,[HR_UTypeID]
      ,[UHR_StatusToUse]
      ,[HR_UTypeSection]
      ,[UHR_RFIDCardNo]
      ,[UHR_DateEdit]
      ,[UHR_RFIDRemark]
      ,[UHR_RFIDReal]
      ,[UHR_RFIDRealDate]
      ,[UHR_RFIDRealRemark]
      ,[UHR_Sex]
      ,[UHR_WorkStart]
      ,[UHR_WorkEnd]
      ,[UHR_EffectDate]
      ,[UHR_CuttingSalaryPaymentDate]
      ,[UHR_LeaderCode3]
      ,[UHR_EffectiveDate]
      ,[UHR_HRCDepartmentName]
      ,[UHR_HRCDepartmentID]
      ,[UHR_Company]
      ,[UHR_HRStaff]
      ,[UHR_MDStaff]
      ,[UHR_ResignStaff]
      ,[UHR_ReportSpecial]
      ,[UHR_LanguageEn]
      ,[UHR_ITRAD]
      ,[UHR_ITRmail]
      ,[UHR_ITRPhoneNumber]
      ,[UHR_RemarkAddUsers]
      ,[UHR_FileName]
      ,[UHR_FileType]
      ,[UHR_CreateBy]
      ,[UHR_UpdateBy]
      ,[UHR_ResignationDueDate]
  FROM [dbo].[tbl_HRS_Users]