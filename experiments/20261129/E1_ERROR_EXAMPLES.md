# E1 — Ví dụ lỗi tiêu biểu (preset id1, tập kiểm thử)

Sinh bằng `scripts/error_examples.py`. Mỗi ví dụ là một cụm thao tác sửa liên tiếp trên âm tiết đã chuẩn hóa VN-EVAL-2, kèm 3 âm tiết ngữ cảnh. Phần trong `[ ]` là chỗ sai. Phân loại theo luật đơn giản (**heuristic**, không phải gán nhãn thủ công):
- `so`: có chữ số hoặc từ chỉ số;
- `ten_rieng`: âm tiết chuẩn viết hoa giữa câu (không áp dụng cho VIVOS vì bản chuẩn toàn chữ hoa);
- `thuat_ngu`: chứa f/j/w/z;
- `ranh_gioi`: chỉ áp cho bộ dài, nằm trong ±2 âm tiết quanh ranh giới segment;
- `khac`: còn lại.

Chọn ví dụ: lần lượt mỗi loại một cụm, cụm lớn trước. Văn bản chuẩn của B06/B07/B09 lấy nguyên từ nguồn và **chưa được người nghe duyệt**. B06/B07 là hội thoại chơi game, nguyên văn có từ tục; giữ nguyên để không sửa dữ liệu chuẩn.

## A01

Số cụm lỗi theo loại: khac=17, ranh_gioi=5, so=18

| # | Loại | Mẫu | Chuẩn | Hệ thống |
|---|---|---|---|---|
| 1 | so | A01_312.724_900 | nghị quyết số [31 ngày 15 tháng 10 năm 2026] của ban chấp | nghị quyết số [ba mươi mốt ngày một mươi năm tháng một mươi năm hai nghìn lẻ hai mươi sáu] của ban chấp |
| 2 | ranh_gioi | A01_312.724_900 | việc tự giác [thường xuyên của mỗi tổ chức đảng và mỗi cán bộ đảng viên] nghị quyết yêu | việc tự giác [] nghị quyết yêu |
| 3 | khac | A01_312.724_900 | nước kính thưa [các đồng] chí đại biểu | nước kính thưa [công] chí đại biểu |
| 4 | so | A01_312.724_900 | nghị quyết số [29 ngày 15 tháng 10 năm 2026] của ban chấp | nghị quyết số [hai mươi chín ngày mười lăm tháng một mươi năm hai nghìn hai mươi sáu] của ban chấp |
| 5 | ranh_gioi | A01_312.724_900 | rút ra được []  | rút ra được [những vấn đề về]  |
| 6 | khac | A01_312.724_900 | được gửi đến [các đồng] chí vì vậy | được gửi đến [công] chí vì vậy |
| 7 | so | A01_312.724_900 | nhất về số [31 ngày 15 tháng 10 năm 2026] về tăng cường | nhất về số [ba mươi ngày một mươi năm tháng một mươi năm hai nghìn hai mươi sáu] về tăng cường |
| 8 | ranh_gioi | A01_312.724_900 | chí kính thưa [đồng] chí tô lâm | chí kính thưa [ông] chí tô lâm |
| 9 | khac | A01_312.724_900 | khuyết điểm hoặc [ít hoặc] khi xuất hiện | khuyết điểm hoặc [] khi xuất hiện |
| 10 | so | A01_312.724_900 | nghị quyết số [30 ngày 15 tháng 10 năm 2026] của ban chấp | nghị quyết số [ba mươi ngày mười lăm tháng một mươi năm hai nghìn lẻ sáu] của ban chấp |

## B06

Số cụm lỗi theo loại: khac=18, ranh_gioi=68, so=38, ten_rieng=29, thuat_ngu=1

| # | Loại | Mẫu | Chuẩn | Hệ thống |
|---|---|---|---|---|
| 1 | ten_rieng | viet_3 | thế lấy kia [swain ấy cho nó dùng chiêu sớm thôi lấy cái này cho swain cho nó trâu cho nó lên galio lắp nốt galio swain] con này con | thì lấy kia [sở huyền để nó rủ chiêu xem sơ vô con lấy này do sở huyền nhờ] con này có |
| 2 | so | viet_3 | trước mặt nó [đúng rồi sức mạnh của nidalee sợ bỏ mẹ nidalee đâu rồi chết rồi ôi mẹ mỏng thế ui mẹ lux kinh thế bùm thôi nguyên sa ăn được áo vãi lồn quá láo mẹ lên garen hai rồi cơ mà ngon] đại ca sett | trước mặt nó [mỏng ấy ui thì bẹo lắc kinh ấy buồm mà nguyên sao ra ban hai này tục đấy] đại ca quá |
| 3 | thuat_ngu | viet_3 | cái hồi máu [cho con này shojin tí nữa kẹp vào] năm tiền hay | riêng hồi máu [ra ngòai giỏi ký nữa kẹt và] năm tiền đấy |
| 4 | ranh_gioi | viet_3 | sett chưa phải [gập bụng nhỉ chưa bây giờ đang gập đây bài mình vẫn] rất khỏe đấy | mà chưa phải [có bụng nữa bà em] rất khỏe đấy |
| 5 | khac | viet_3 | mình nhìn cứng [vãi cứt bài này á gặp quái hay] gì đấy ông | mình nhìn cứng [quá cứ để ăn này nhé cao quái thì] gì đấy ông |
| 6 | ten_rieng | viet_3 | chia sẻ từ [solotop từ solotop thằng này mới hay đầu tank được chết rồi] mẹ quên mất | chia sẻ từ [solo top từ solo tốt phản ánh hòai đồ thành nữa chị nói] mẹ quên mất |
| 7 | so | viet_3 | cái đồ này [đồ gì lấy luôn quyền năng này ngon nó ngồi gập bụng tích quên mất không lùi mấy con này xuống một hàng cho cho sett nó gập bụng sướng bùm ăn được trận này] ăn được zeri | cái đồ này [rồi đấy luôn đây này quên nắng thế muốn ngồi nó ngồi vào bụng tích cho nó xem xét nó gặp bụng sứu không được đấy anh được dạ em] ăn được z |
| 8 | ranh_gioi | viet_3 | à bị nuốt [nhở à bị vút thua thua ít thôi thua ít] thôi mình thua | là bị nuốt [chứa a về hưu thua từ thuô thuỗi thôi thuế thuỗi] thôi mình thua |
| 9 | khac | viet_3 | kiên định này [thêm cái đồ] hồi máu này | quyết định này [đừng có độc] hồi máu hay |
| 10 | ten_rieng | viet_3 | đồ hồi máu [này nữa ừ con galio con galio đồ đẹp galio] không phải sylas | độc hồi máu [hay nữa hãy là vâng liệu cái lưu ở đó đi học] không phải là |

## B07

Số cụm lỗi theo loại: khac=29, ranh_gioi=67, so=51, ten_rieng=14, thuat_ngu=3

| # | Loại | Mẫu | Chuẩn | Hệ thống |
|---|---|---|---|---|
| 1 | ten_rieng | viet_1 | gì nữa mà [lắp ở đấy thêm shojin nữa] cũng được thôi | gì nữa mà [đẹp tiếp cận đi lấy cái su di nữa đ] cũng được không |
| 2 | so | viet_1 | nó không phải [giáp với kháng phép nhé nên chống chịu 30 tiền lên 2 tiền lên được 6 rưỡi rồi nhỉ sau đẩy 6 cho con gì vào cho con này thay luôn vi rồi thay xong cho ionia vào hoặc] một nếu nó | nó không phải [là giáp và càng phép nha chống trị của ba tiền mười hai tiền nó số lên] một nếu mà |
| 3 | thuat_ngu | viet_1 | quả cầu bóng [ấy zoe] đợi tí giờ | quả cầu bóng [ngủ rồi yêu y] đợi tí giờ |
| 4 | ranh_gioi | viet_1 | lại khổ rồi [lại giảm hồi máu này đừng đừng đừng cứ để đấy] khỏe nhưng không | quá khổ rồi [đấy có khổ là được à thôi đừng dừng dừng cái tức áo hãy] khỏe nhưng mà |
| 5 | khac | viet_1 | nhiều chỉ số [mẹ thắng rồi thắng mẹ rồi] chưa chắc thắng | nhiều chỉ số [vẫn mẹ anh thắng hỏi thôi đành chỗi thắng] chưa chắc chỗi |
| 6 | ten_rieng | viet_1 | đấy thế đấy [hôm đấy mẹ ván đẹp sona bán bán] món này thôi | nó thế đấy [là vẻ rõ ràng đẹp ở xuân à bạn mang] món này rồi |
| 7 | so | viet_1 | đi comment dạo [đi comment dạo chứ gì thế để bấm cho tôi xem bao follow cứ cho chéo chứ gì chéo chéo tôi cũng dạo này] làm thế mà | đi comment dạo [không cứ chó chéo rồi tôi mới dọn đánh] làm thế mà |
| 8 | thuat_ngu | viet_1 | thôi đúng không [đây cho con] gấu vào rồi | thôi đúng không [ê john] gấu vào đây |
| 9 | ranh_gioi | viet_1 | không có đồ [hồi máu à thua mình thua thôi demacia tăng chỉ số gì] tăng nhiều chỉ | không có đồ [khổng lồ khổng lồ khỏi máu 哦 thuốc thuốc thuốc 对你们现在当起伏的] tăng nhiều chỉ |
| 10 | khac | viet_1 | tôi vừa chơi [ấn đấy xong ông chơi ấn đấy à] hay là chơi | tôi vừa chơi [còn thấy sao ông ông trời đất] hay là chơi |

## B09

Số cụm lỗi theo loại: khac=111, so=18, thuat_ngu=20

| # | Loại | Mẫu | Chuẩn | Hệ thống |
|---|---|---|---|---|
| 1 | so | 113993 | gì là lấy [cột name from sau from là tên bảng ông muốn lấy]  | gì là lấy [một tên phờ ron sau phờ ron và tên bảo một lệnh]  |
| 2 | thuat_ngu | 115009 |  [và docker command nó sẽ sử dụng đến gọi là docker api]  |  [ah luk kuman no sez umen hola luk y viyan]  |
| 3 | khac | 115345 |  [tuyệt vời tuyệt vời ok thì để kết thúc thì thường cái câu cửa miệng của indie games]  |  [tương lai tương lai okay]  |
| 4 | so | 113244 |  [được tối ưu hóa bằng gradient]  |  [nếu tôi không có lợi ích gì ạ]  |
| 5 | thuat_ngu | 114517 | mình lấy cái [sơ sồ úp token] đó | mình lấy cái [sân xây web thấp gần] đó |
| 6 | khac | 114379 | còn về [log của về user họ accept với contest thì chúng ta hãy lock] về id | còn về [lót của cái vueser hả xét với phần test thì nó sẽ lóc] về id |
| 7 | so | 114696 | vào đây access [codes hiểu không thì nó vào]  | vào đây access [to code]  |
| 8 | thuat_ngu | 115018 | bạn cái cái [data frame bây giờ nha df]  | vậy cái cái [dataframe gì nha dfk]  |
| 9 | khac | 113386 |  [bấm connect metamask để móc các tài khỏan]  |  [bám cỏ nách metamask dưới mốc]  |
| 10 | so | 115450 | led bảy không [chấm ba sáu bốn số katot]  | modulette bảy không [chuẩn ba mươi sáu vốn số cây tốt]  |

## VIVOS

Số cụm lỗi theo loại: khac=362, so=17, thuat_ngu=2

| # | Loại | Mẫu | Chuẩn | Hệ thống |
|---|---|---|---|---|
| 1 | so | VIVOSDEV10_090 | vừa [được trao tặng giải thưởng nhà nước]  | vừa [ở cao cạnh dãy hở ngàn ốt]  |
| 2 | thuat_ngu | VIVOSDEV04_T015 | tất cả các [em phò]  | tất cả các [game ford]  |
| 3 | khac | VIVOSDEV10_140 | chàng trai [lồm cồm bò dậy mặt mày xanh lét] như tàu lá | chàng trai [lòm còm bồi dậy mạch màu xanh đét] như tàu áo |
| 4 | so | VIVOSDEV06_126 | càng giống áo [quí nàng càng mốt]  | càng giống áo [qúy nàng gàn mót]  |
| 5 | thuat_ngu | VIVOSDEV02_R192 | đó là do [dan] còn quá trẻ | đó là do [jenn] còn quá trẻ |
| 6 | khac | VIVOSDEV02_R087 |  [tiếng mã tấu sắc lạnh chạm] nhau và cả |  [tí mã đói sách lặn chảy] nhau và cả |
| 7 | so | VIVOSDEV10_249 | không hai [bốn sáu tám]  | không hai [nghìn bốn trăm sáu mươi]  |
| 8 | khac | VIVOSDEV13_105 | tía tai nhóc [] thua chị một | tía tai nhóc [đỏ mặt tía tai nhóc] thua chị một |
| 9 | so | VIVOSDEV02_R076 | thay vì [bốn giờ] như trước đây | thay vì [04 00] như trước đây |
| 10 | khac | VIVOSDEV02_R045 | cô cứ nhè [ngay cái nọng cá trê]  | cô cứ nhè [cái nọc cái chê]  |

## FLEURS

Số cụm lỗi theo loại: khac=628, so=248, ten_rieng=330, thuat_ngu=16

| # | Loại | Mẫu | Chuẩn | Hệ thống |
|---|---|---|---|---|
| 1 | ten_rieng | 15649676027073048840 | cử lâm thời [provisional electoral council cep] mới gồm chín | cử lâm thời [rò v c hôm ellis togon crow khi ceb] mới gồm chín |
| 2 | so | 14749734800013766761 | thích ngược với [802 11a 802 11b và 802 11g] với điều kiện | thích ngược với [tám trăm lẻ hai mười một a tám trăm lẻ hai chấm mười một b và tám trăm lẻ hai chấm mười một g] với điều kiện |
| 3 | thuat_ngu | 4044844413876101082 | thiết kế một [website về chuyến đi của họ] tới thủ phủ | thiết kế một [vê] tới thủ phủ |
| 4 | khac | 16020693231344091246 |  [ion hydro là proton] đã bị lọai |  [ai ông hydrgo là gầu tông] đã bị lọai |
| 5 | ten_rieng | 14566257005506189223 | cũng trình bày [chhappan bhog bhajan ca kĩ raju khandelwal hát] cùng ông | cũng trình bày [chabban hong hajan ca sĩ gayu khandevê képat hét] cùng ông |
| 6 | so | 9102417567412241446 | hình thực sự [larson và lafasto 1989 tr 109] cũng là thành | hình thực sự [lạchson và lafatos năm một nghìn chín trăm tám mươi chín cheng một trăm lẻ chín] cũng là thành |
| 7 | thuat_ngu | 11315518524428693646 | đã phát hiện [chất xê zi và i ốt] phóng xạ tại | đã phát hiện [chắc jay z và iốt] phóng xạ tại |
| 8 | khac | 15261400524439885401 | phụ nữ cao [niên khi bà cần nhà] vệ sinh mendoza | phụ nữ cao [riêng nên bà cằn] vệ sinh mendoza |
| 9 | ten_rieng | 8294981910226026667 | cử lâm thời [provisional electoral council cep] mới gồm chín | cử lâm thời [rovice sinon alice thornton khan siêu ceb] mới gồm chín |
| 10 | so | 16803373394408292053 | hình thực sự [larson và lafasto 1989 tr 109] cũng là thành | hình thực sự [laxon và lafatto một nghìn chín trăm tám mươi chín trang một trăm lẻ chín] cũng là thành |
